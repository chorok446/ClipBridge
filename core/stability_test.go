package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testDesktop(t *testing.T, h *hub) (*Desktop, func(func(Event) bool) Event) {
	t.Helper()
	events := make(chan Event, 256)
	d := &Desktop{dir: t.TempDir(), downloads: t.TempDir(), hub: h, config: prefs{Mode: "hub"}, wake: make(chan struct{}, 1), emit: func(e Event) { events <- e }}
	t.Cleanup(d.disconnect)
	return d, func(match func(Event) bool) Event {
		t.Helper()
		timeout := time.After(3 * time.Second)
		for {
			select {
			case e := <-events:
				if match(e) {
					return e
				}
			case <-timeout:
				t.Fatal("expected event did not arrive")
			}
		}
	}
}

func store(t *testing.T, h *hub, sender, name string) FileInfo {
	t.Helper()
	info, err := h.storeFileFromReader(sender, name, "", 1, strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestDisconnectStopsWaitingFiles(t *testing.T) {
	h, _ := testHub(t)
	d, _ := testDesktop(t, h)
	src := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(src, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := d.connection()
	d.sending.Lock() // Another upload is running.
	done := make(chan struct{})
	for i := 0; i < 5; i++ {
		m := d.begin(ctx, "a.bin", true)
		go func() { d.sendFile(ctx, m, h, Credentials{}, src, ""); done <- struct{}{} }()
	}
	d.Do(Command{Op: "reset"})
	d.sending.Unlock()
	for i := 0; i < 5; i++ {
		<-done
	}
	if n := len(h.files); n != 0 {
		t.Fatalf("%d files sent after disconnecting", n)
	}
}

func TestCancelInterruptsNetworkCall(t *testing.T) {
	h, addr := testHub(t)
	c := connect(t, h, addr)
	rev := c.send(t, Request{Op: "watch"}).ID
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	if _, _, err := exchangeContext(ctx, addr, c.Pin, Request{Op: "watch", Token: c.Token, After: rev}); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("not interrupted: %v after %v", err, time.Since(start))
	}
}

func TestSlowFileDoesNotHoldUpClipboard(t *testing.T) {
	h, addr := testHub(t)
	phone := connect(t, h, addr)
	d, wait := testDesktop(t, h)
	d.handle(Command{Op: "auto", Sharing: shareReceive})
	wait(func(e Event) bool { return e.Kind == "link" })
	d.receiving.Lock() // A large download is running.
	store(t, h, digest([]byte(phone.Token)), "big.bin")
	phone.send(t, Request{Op: "put", Text: "meanwhile"})
	wait(func(e Event) bool { return e.Kind == "autoClip" && e.Value == "meanwhile" })
	d.receiving.Unlock()
	saved := wait(func(e Event) bool { return e.Kind == "fileSaved" }).Value
	if filepath.Base(saved) != "big.bin" {
		t.Fatal(saved)
	}
}

func TestSettingsSurviveFullQueue(t *testing.T) {
	h, _ := testHub(t)
	d, wait := testDesktop(t, h)
	d.config.Sharing, d.auto = shareSend, true
	for i := 0; i < 40; i++ {
		d.Do(Command{Op: "put", Auto: true, Text: "secret"})
	}
	for i := 0; i < 40; i++ {
		d.Do(Command{Op: "history"})
	}
	d.Do(Command{Op: "auto", Sharing: shareManual})
	if n := len(d.queue); n != 2 { // One history request, then the switch.
		t.Fatalf("%d commands queued", n)
	}
	d.handle(d.next())
	d.handle(d.next())
	wait(func(e Event) bool { return e.Value == "자동 공유 꺼짐" })
	if d.auto || h.handle(Request{Op: "get"}, true).Text != "" {
		t.Fatal("still sending")
	}
	d.Do(Command{Op: "putFile", Path: "x"})
	d.Do(Command{Op: "revoke"})
	d.Do(Command{Op: "reset"})
	if len(d.queue) != 2 || d.queue[0].Op != "revoke" || d.queue[1].Op != "reset" {
		t.Fatalf("after reset: %+v", d.queue)
	}
}

func TestUnsavedSharingIsReported(t *testing.T) {
	h, _ := testHub(t)
	d, wait := testDesktop(t, h)
	d.config.Sharing, d.auto = shareSend, true
	d.dir = filepath.Join(d.dir, "file")
	if err := os.WriteFile(d.dir, nil, 0600); err != nil { // Not a folder, so nothing can be saved.
		t.Fatal(err)
	}
	d.handle(Command{Op: "auto", Sharing: shareManual})
	wait(func(e Event) bool {
		return strings.HasPrefix(e.Value, "자동 공유 설정을 저장하지 못했습니다")
	})
	if d.auto {
		t.Fatal("must stop even if the setting can't be saved")
	}
}

func TestFilesSurviveLongAbsence(t *testing.T) {
	h, addr := testHub(t)
	phone := connect(t, h, addr)
	h.handle(Request{Op: "put", Text: "seen"}, true)
	last := phone.send(t, Request{Op: "watch"}).ID
	h.mu.Lock() // The phone goes away and the last item it saw expires.
	h.itemUntil = time.Now().Add(-time.Second)
	h.events[0].expires = h.itemUntil
	h.expireIfNeeded()
	h.mu.Unlock()
	file := store(t, h, "local", "missed.txt")
	for i := 0; i < 2*maxEvents; i++ {
		h.handle(Request{Op: "put", Text: "copy"}, true)
	}
	got := phone.send(t, Request{Op: "watch", After: last})
	if got.File == nil || got.File.ID != file.ID {
		t.Fatalf("missed the file: %+v", got)
	}
	if n := len(h.events); n != maxEvents+1 {
		t.Fatalf("%d events kept", n)
	}
	n := 0
	for after := got.ID; after != h.revision; n++ {
		next := phone.send(t, Request{Op: "watch", After: after})
		if next.File != nil {
			t.Fatal("file delivered twice")
		}
		after = next.ID
	}
	if n != maxEvents {
		t.Fatalf("%d clips delivered", n)
	}
}

func TestEvictedFileLeavesHistory(t *testing.T) {
	h, _ := testHub(t)
	first := store(t, h, "local", "first.bin")
	h.mu.Lock()
	h.files[0].info.Size = maxSpooledBytes // Pretend that it fills the spool.
	h.mu.Unlock()
	second := store(t, h, "local", "second.bin")
	list := h.handle(Request{Op: "history"}, true).History
	if len(list) != 1 || list[0].ID != second.ID || len(h.events) != 1 || h.events[0].id != second.ID {
		t.Fatalf("%s is still offered: %+v", first.ID, list)
	}
}

func TestEventImagesAreBounded(t *testing.T) {
	h, _ := testHub(t)
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := 0; i < 10; i++ {
		h.pushEvent(busEvent{kind: "clip", image: make([]byte, MaxImage), expires: time.Now().Add(time.Minute)})
	}
	total := 0
	for _, ev := range h.events {
		total += len(ev.image)
	}
	if total != maxHistoryImageBytes || len(h.events[9].image) == 0 {
		t.Fatalf("%d bytes held", total)
	}
	for i := range h.events {
		h.events[i].expires = time.Now().Add(-time.Second)
	}
	if h.pruneEvents(); len(h.events) != 0 {
		t.Fatal("expired events kept")
	}
}

func TestDeviceListCanBecomeEmpty(t *testing.T) {
	h, addr := testHub(t)
	connect(t, h, addr)
	d, wait := testDesktop(t, h)
	d.handle(Command{Op: "revoke"})
	b, _ := json.Marshal(wait(func(e Event) bool { return e.Kind == "history" }))
	if !strings.Contains(string(b), `"devices":[]`) {
		t.Fatalf("the Mac app can't tell that the list is empty: %s", b)
	}
	d.handle(Command{Op: "clearHistory"})
	b, _ = json.Marshal(wait(func(e Event) bool { return e.Kind == "history" }))
	if !strings.Contains(string(b), `"devices":null`) {
		t.Fatalf("clearing the history must not change the devices: %s", b)
	}
}

// slowReader checks the folder while the file is still arriving.
type slowReader struct{ check func() }

func (r slowReader) Read(p []byte) (int, error) { r.check(); return copy(p, "x"), nil }

func TestUnfinishedDownloadHasNoFinalName(t *testing.T) {
	dir := t.TempDir()
	final := filepath.Join(dir, "report.pdf")
	path, err := SaveUniqueFile(dir, "report.pdf", slowReader{func() {
		if _, err := os.Stat(final); err == nil {
			t.Error("incomplete file is visible")
		}
	}}, 3)
	if err != nil || path != final {
		t.Fatal(path, err)
	}
	if b, _ := os.ReadFile(final); string(b) != "xxx" {
		t.Fatalf("%q", b)
	}
	if _, err := SaveUniqueFile(dir, "cut.pdf", bytes.NewReader([]byte("x")), 3); err == nil {
		t.Fatal("accepted a short file")
	}
	stale, fresh := filepath.Join(dir, partialPrefix+"old"+partialSuffix), filepath.Join(dir, partialPrefix+"new"+partialSuffix)
	os.WriteFile(stale, nil, 0600)
	os.WriteFile(fresh, nil, 0600)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(stale, old, old)
	cleanPartials(dir)
	left, _ := os.ReadDir(dir)
	if len(left) != 2 || left[0].Name() != filepath.Base(fresh) || left[1].Name() != "report.pdf" {
		t.Fatalf("left behind: %v", left)
	}
}

func TestRemoveOneDevice(t *testing.T) {
	h, addr := testHub(t)
	lost, kept := connect(t, h, addr), connect(t, h, addr)
	lost.send(t, Request{Op: "put", Text: "from the old phone", Device: "Old phone"})
	kept.send(t, Request{Op: "devices", Device: "Laptop"})
	lostID := publicDeviceID(digest([]byte(lost.Token)))
	for _, dev := range h.handle(Request{Op: "devices"}, true).Devices {
		if dev.Seen == 0 {
			t.Fatalf("hub does not know when %s was seen", dev.Name)
		}
	}
	for _, dev := range kept.send(t, Request{Op: "devices"}).Devices {
		if dev.Seen != 0 {
			t.Fatal("activity shown to other devices")
		}
	}

	// It waits for changes and downloads a large file that it does not read.
	big := bytes.Repeat([]byte("x"), 32<<20)
	info, err := h.storeFileFromReader("local", "big.bin", "", len(big), bytes.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := dialPinned(context.Background(), addr, lost.Pin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var head Reply
	if writePacket(conn, Request{Op: "getFile", Token: lost.Token, ItemID: info.ID}) != nil || readPacket(conn, &head) != nil || head.Size != len(big) {
		t.Fatalf("download: %+v", head)
	}
	waiting := make(chan error, 1)
	rev := lost.send(t, Request{Op: "watch"}).ID
	go func() {
		_, _, err := exchange(addr, lost.Pin, Request{Op: "watch", Token: lost.Token, After: rev})
		waiting <- err
	}()
	time.Sleep(50 * time.Millisecond)

	d, wait := testDesktop(t, h)
	d.handle(Command{Op: "removeDevice", Target: lostID})
	if e := wait(func(e Event) bool { return e.Kind == "count" }); e.Count != 1 {
		t.Fatalf("count: %d", e.Count)
	}
	if e := wait(func(e Event) bool { return e.Kind == "history" }); len(e.Devices) != 1 || e.Devices[0].Name != "Laptop" {
		t.Fatalf("devices: %+v", e.Devices)
	}
	wait(func(e Event) bool { return e.Value == "Old phone 연결을 해제했습니다" })
	select {
	case err := <-waiting:
		if err == nil {
			t.Fatal("removed device still receives changes")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("removed device is still connected")
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := io.Copy(io.Discard, conn); err == nil && n == int64(len(big)) {
		t.Fatal("download finished after removal")
	}
	if _, _, err := exchange(addr, lost.Pin, Request{Op: "get", Token: lost.Token}); err == nil {
		t.Fatal("removed device has access")
	}

	list := kept.send(t, Request{Op: "history"}).History
	if len(list) != 2 || list[1].From != "Old phone" {
		t.Fatalf("history of the others changed: %+v", list)
	}
	d.handle(Command{Op: "removeDevice", Target: lostID})
	wait(func(e Event) bool { return e.Value == "이미 해제된 기기입니다" })
	if _, _, err := exchange(addr, kept.Pin, Request{Op: "removeDevice", Token: kept.Token, Target: "hub"}); err == nil {
		t.Fatal("a client can remove devices")
	}

	h.stop()
	next, err := startHub(h.path, "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer next.stop()
	if next.count() != 1 {
		t.Fatal("removal not saved")
	}
}

// blockingReader delivers half of a file and then waits, like a stalled network.
type blockingReader struct {
	sent chan struct{}
	stop <-chan struct{}
	n    int
}

func (r *blockingReader) Read(p []byte) (int, error) {
	if r.n++; r.n == 1 {
		return copy(p, "12345"), nil
	}
	if r.n == 2 {
		close(r.sent)
	}
	<-r.stop
	return 0, io.ErrUnexpectedEOF
}

func TestTransferProgressAndCancel(t *testing.T) {
	h, _ := testHub(t)
	d, wait := testDesktop(t, h)
	ctx := d.connection()
	first, second := d.begin(ctx, "first.bin", false), d.begin(ctx, "second.bin", true)
	src := &blockingReader{sent: make(chan struct{}), stop: first.ctx.Done()}
	dir := t.TempDir()
	result := make(chan error, 1)
	go func() {
		defer d.end(first)
		_, err := SaveUniqueFile(dir, "first.bin", first.count(src, "first.bin", 10), 10)
		result <- err
	}()
	<-src.sent
	got := wait(func(e Event) bool { return e.Kind == "transfer" && e.Transfer.Percent > 0 }).Transfer
	if *got != (Transfer{Name: "first.bin", Percent: 50, Waiting: 1}) {
		t.Fatalf("%+v", got)
	}

	path := filepath.Join(t.TempDir(), "second.bin")
	if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	d.Do(Command{Op: "putFile", Path: path}) // Not even started yet.
	d.Do(Command{Op: "cancelTransfers"})
	if err := <-result; err == nil {
		t.Fatal("cancelled file was saved")
	}
	d.sendFile(ctx, second, h, Credentials{}, path, "")
	if left, _ := os.ReadDir(dir); len(left) != 0 || len(h.files) != 0 || len(d.queue) != 0 {
		t.Fatalf("after cancelling: %v, %d sent, %d queued", left, len(h.files), len(d.queue))
	}
	wait(func(e Event) bool { return e.Kind == "transfer" && e.Transfer == nil })
	if ctx.Err() != nil {
		t.Fatal("cancelling files must not disconnect")
	}
	d.sendFile(ctx, d.begin(ctx, "again", true), h, Credentials{}, path, "")
	if len(h.files) != 1 {
		t.Fatal("can't send after cancelling")
	}
}
