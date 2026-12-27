package core

import (
	"context"
	"io"
	"slices"
	"sync/atomic"
	"time"
)

// Transfer describes the files on their way, for the progress line of the apps.
type Transfer struct {
	Name    string `json:"name"`
	Sending bool   `json:"sending"`
	Percent int    `json:"percent"`
	Waiting int    `json:"waiting"` // Files after this one.
}

// Short transfers end before the first report, so small files don't flicker by.
const reportInterval = 300 * time.Millisecond

// moving is one file that is being transferred or waits for its turn.
type moving struct {
	ctx     context.Context
	cancel  context.CancelFunc
	sending bool
	name    atomic.Value
	size    atomic.Int64 // Zero until the transfer starts.
	done    atomic.Int64
}

// count reports what is read from r as progress and stops reading once cancelled.
func (m *moving) count(r io.Reader, name string, size int) io.Reader {
	if m == nil {
		return r
	}
	m.name.Store(name)
	m.size.Store(int64(size))
	return countingReader{m, r}
}

type countingReader struct {
	m *moving
	r io.Reader
}

func (c countingReader) Read(p []byte) (int, error) {
	if err := c.m.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	c.m.done.Add(int64(n))
	return n, err
}

// begin announces a file before it waits for its turn. Call end when it is finished.
func (d *Desktop) begin(parent context.Context, name string, sending bool) *moving {
	m := &moving{sending: sending}
	m.ctx, m.cancel = context.WithCancel(parent)
	m.name.Store(name)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.moving = append(d.moving, m)
	if !d.reporting {
		d.reporting = true
		go d.reportTransfers()
	}
	return m
}

func (d *Desktop) end(m *moving) {
	m.cancel()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.moving = slices.DeleteFunc(d.moving, func(other *moving) bool { return other == m })
}

func (d *Desktop) reportTransfers() {
	tick := time.NewTicker(reportInterval)
	defer tick.Stop()
	var last *Transfer
	for range tick.C {
		now := d.currentTransfer()
		if now == nil {
			if last != nil {
				d.event(Event{Kind: "transfer"})
			}
			return
		}
		if last == nil || *last != *now {
			d.event(Event{Kind: "transfer", Transfer: now})
		}
		last = now
	}
}

// currentTransfer returns nil, and lets the next begin start a new report, when all is done.
func (d *Desktop) currentTransfer() *Transfer {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.moving) == 0 {
		d.reporting = false
		return nil
	}
	m := d.moving[0]
	for _, other := range d.moving {
		if other.size.Load() > 0 {
			m = other
			break
		}
	}
	t := &Transfer{Name: m.name.Load().(string), Sending: m.sending, Waiting: len(d.moving) - 1}
	if size := m.size.Load(); size > 0 {
		t.Percent = int(m.done.Load() * 100 / size)
	}
	return t
}

// cancelTransfers stops every file, also those that wait. Received files stay in the
// history, so they can still be fetched.
func (d *Desktop) cancelTransfers() {
	d.mu.Lock()
	found := len(d.moving) > 0
	for _, m := range d.moving {
		m.cancel()
	}
	before := len(d.queue)
	d.queue = slices.DeleteFunc(d.queue, func(q Command) bool { return q.Op == "putFile" })
	found = found || len(d.queue) < before
	d.mu.Unlock()
	if found {
		go d.status(T("파일 전송을 취소했습니다")) // The caller may be the thread that shows it.
	}
}
