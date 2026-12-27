package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type Command struct {
	Image   []byte `json:"image,omitempty"`
	Op      string `json:"op"`
	Host    string `json:"host"`
	Code    string `json:"code"`
	Text    string `json:"text"`
	ItemID  string `json:"itemId,omitempty"`
	Target  string `json:"target,omitempty"`
	Path    string `json:"path,omitempty"`
	Auto    bool   `json:"auto"`
	Sharing int    `json:"sharing,omitempty"`
}

type Event struct {
	Image   []byte        `json:"image,omitempty"`
	History []HistoryItem `json:"history,omitempty"`
	Devices []DeviceInfo  `json:"devices"` // null leaves the known devices unchanged
	Kind    string        `json:"kind"`
	Value   string        `json:"value"`
	Host    string        `json:"host"`
	Count   int           `json:"count"`
	Sharing int           `json:"sharing"`
	From    string        `json:"from,omitempty"`
	// Transfer is null in a "transfer" event once every file is done.
	Transfer *Transfer `json:"transfer,omitempty"`
}

// Sharing modes, stored in desktop.json and used by every client UI.
const (
	shareManual = iota
	shareReceive
	shareBoth
	shareSend
)

func receives(mode int) bool { return mode == shareReceive || mode == shareBoth }
func sends(mode int) bool    { return mode == shareBoth || mode == shareSend }

type prefs struct {
	Mode    string
	Cred    Credentials
	Sharing int
}

func hosts() string {
	var list []string
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ip, _, _ := net.ParseCIDR(a.String())
			if ip.To4() != nil && ip.IsPrivate() {
				list = append(list, ip.String())
			}
		}
	}
	return strings.Join(list, ", ")
}

type Desktop struct {
	dir       string
	downloads string
	config    prefs
	hub       *hub
	auto      bool // Automatic sending is on.
	watching  bool
	unwatch   context.CancelFunc
	emit      func(Event)
	writes    sync.Mutex
	sending   sync.Mutex
	receiving sync.Mutex
	updating  sync.Mutex

	mu        sync.Mutex // Guards the fields below, which Do uses from any goroutine.
	queue     []Command
	wake      chan struct{}
	link      context.Context // Everything that talks to the current hub ends with it.
	unlink    context.CancelFunc
	moving    []*moving
	reporting bool
}

// connection returns the context of the current hub connection.
func (d *Desktop) connection() context.Context {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.link == nil {
		d.link, d.unlink = context.WithCancel(context.Background())
	}
	return d.link
}

// disconnect ends all transfers at once. The link stays cancelled until forget, so
// that a command already running can't start another one.
func (d *Desktop) disconnect() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.unlink != nil {
		d.unlink()
	}
}

func (d *Desktop) forget() {
	d.disconnect()
	d.mu.Lock()
	d.link, d.unlink = nil, nil
	d.mu.Unlock()
}

func (d *Desktop) resolveDownloads() (string, error) {
	if d.downloads != "" {
		if err := os.MkdirAll(d.downloads, 0755); err != nil {
			return "", err
		}
		return d.downloads, nil
	}
	return DownloadsDir()
}

func (d *Desktop) event(e Event) {
	d.writes.Lock()
	defer d.writes.Unlock()
	d.emit(e)
}

func (d *Desktop) status(s string) { d.event(Event{Kind: "status", Value: s}) }

// failure reports err unless it only reflects that ctx was cancelled on purpose.
func (d *Desktop) failure(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	var netErr net.Error
	if errors.Is(err, errPin) {
		d.status(T(errPin.Error()))
	} else if errors.As(err, &netErr) {
		d.status(T("허브에 연결할 수 없습니다. IP와 네트워크를 확인하세요"))
	} else {
		d.status(T(err.Error()))
	}
}

func (d *Desktop) show() {
	e := Event{Kind: "mode", Value: d.config.Mode, Host: d.config.Cred.Host, Sharing: d.config.Sharing}
	if d.hub != nil {
		e.Host = hosts()
		e.Count = d.hub.count()
	}
	d.event(e)
}

// Takes the connection explicitly: background goroutines must not read d.config.
func (d *Desktop) emitHistory(ctx context.Context, h *hub, cred Credentials) {
	if res, err := perform(ctx, h, cred, Request{Op: "history"}); err == nil && ctx.Err() == nil {
		list := res.History
		if list == nil {
			list = []HistoryItem{}
		}
		if English {
			translateHistory(list)
		}
		devs := res.Devices
		if devs == nil {
			devs = []DeviceInfo{}
		}
		d.event(Event{Kind: "history", History: list, Devices: devs})
	}
}

// Runs outside the action queue so a large upload never delays clipboard sharing.
func (d *Desktop) sendFile(ctx context.Context, m *moving, h *hub, cred Credentials, path, target string) {
	d.sending.Lock()
	defer d.sending.Unlock()
	defer d.end(m)
	if m.ctx.Err() != nil { // Cancelled or disconnected while waiting.
		return
	}
	d.status(T("파일 전송 중 · ") + filepath.Base(path))
	var info FileInfo
	var err error
	if h != nil {
		info, err = h.storeLocalFile(m, path, target)
	} else {
		info, err = uploadFileClient(m, cred, path, target)
	}
	if err != nil {
		d.failure(m.ctx, err)
		return
	}
	if ctx.Err() != nil {
		return
	}
	d.status(fmt.Sprintf(T("파일 전송 완료 · %s (%s)"), info.Name, humanBytes(info.Size)))
	d.emitHistory(ctx, h, cred)
}

// Files are fetched one at a time beside the watch loop, so that a large one never
// holds up the clipboard.
func (d *Desktop) autoReceiveFile(m *moving, h *hub, cred Credentials, id string) {
	d.receiving.Lock()
	defer d.receiving.Unlock()
	d.receiveFile(m, h, cred, id)
}

func (d *Desktop) receiveFile(m *moving, h *hub, cred Credentials, id string) {
	defer d.end(m)
	if m.ctx.Err() != nil {
		return
	}
	dir, err := d.resolveDownloads()
	if err != nil {
		d.failure(m.ctx, err)
		return
	}
	cleanPartials(dir)
	saved, _, err := downloadFileToDir(m, h, cred, id, dir)
	if err != nil {
		d.failure(m.ctx, err)
		return
	}
	d.event(Event{Kind: "fileSaved", Value: saved})
	d.status(T("파일 저장 완료 · ") + filepath.Base(saved))
}

// The hub connection is watched in every mode so that its state and the history
// stay current. Content is applied only while automatic receiving is on.
func (d *Desktop) startWatch() {
	if d.unwatch != nil {
		d.unwatch()
	}
	ctx, cancel := context.WithCancel(d.connection())
	d.unwatch = cancel
	d.watching = true
	d.auto = sends(d.config.Sharing)
	go d.watch(ctx, d.hub, d.config.Cred, receives(d.config.Sharing))
}

func (d *Desktop) handle(c Command) {
	path := filepath.Join(d.dir, "desktop.json")
	ctx := d.connection()
	switch c.Op {
	case "init":
		var p prefs
		if err := load(path, &p); err != nil && !os.IsNotExist(err) {
			d.status(T("설정 파일을 읽을 수 없습니다"))
			return
		}
		if p.Sharing < shareManual || p.Sharing > shareSend {
			p.Sharing = 0
		}
		if p.Mode == "hub" {
			d.config.Sharing = p.Sharing
			d.handle(Command{Op: "hub"})
			return
		}
		d.config = p
		d.show()
		if p.Mode == "client" {
			d.startWatch()
		}
	case "hub":
		if d.hub != nil {
			d.config.Mode = "hub"
			d.show()
			if !d.watching {
				d.startWatch()
			}
			return
		}
		h, err := startHub(filepath.Join(d.dir, "identity.json"), ":"+Port, func(n int) {
			d.event(Event{Kind: "paired", Count: n})
			d.Do(Command{Op: "history"})
		})
		if err != nil {
			d.status(T("허브를 시작할 수 없습니다. 포트 48321 또는 설정 폴더를 확인하세요"))
			return
		}
		next := prefs{Mode: "hub", Sharing: d.config.Sharing}
		if save(path, next) != nil {
			h.stop()
			d.status(T("설정을 저장할 수 없습니다"))
			return
		}
		d.hub, d.config = h, next
		d.show()
		d.status(T("허브 실행 중"))
		d.startWatch()
	case "invite":
		if d.hub == nil {
			return
		}
		d.show()
		d.event(Event{Kind: "invite", Value: d.hub.invite()})
	case "revoke":
		if d.hub == nil {
			return
		}
		err := d.hub.revoke()
		d.event(Event{Kind: "paired"})
		d.event(Event{Kind: "history", History: []HistoryItem{}, Devices: []DeviceInfo{}})
		if err != nil {
			d.status(T("연결 해제 저장 실패"))
			return
		}
		d.status(T("모든 기기 연결을 해제했습니다"))
	case "removeDevice":
		if d.hub == nil {
			return
		}
		name, err := d.hub.remove(c.Target)
		d.event(Event{Kind: "count", Count: d.hub.count()})
		d.emitHistory(ctx, d.hub, d.config.Cred)
		switch {
		case errors.Is(err, errUnknownDevice):
			d.status(T(err.Error()))
		case err != nil:
			d.status(T("연결을 해제했지만 저장하지 못했습니다. 앱을 다시 실행하면 이 기기가 다시 연결될 수 있습니다"))
		default:
			d.status(fmt.Sprintf(T("%s 연결을 해제했습니다"), name))
		}
	case "reset":
		d.auto, d.watching = false, false
		d.forget()
		if d.hub != nil {
			d.hub.stop()
			d.hub = nil
		}
		d.config = prefs{}
		d.show()
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			d.status(T("설정을 삭제하지 못했습니다"))
			return
		}
		d.event(Event{Kind: "history", History: []HistoryItem{}})
		d.status(T("연결 중지"))
	case "pair":
		if d.config.Mode != "" {
			return
		}
		d.status(T("허브 확인 중…"))
		cred, err := pair(ctx, strings.TrimSpace(c.Host), c.Code)
		if err != nil {
			d.failure(ctx, err)
			return
		}
		next := prefs{Mode: "client", Cred: cred}
		if save(path, next) != nil {
			d.status(T("설정을 저장할 수 없습니다"))
			return
		}
		d.config = next
		d.show()
		d.status(T("연결 완료"))
		d.startWatch()
	case "auto":
		if d.config.Mode == "" {
			return
		}
		sharing := c.Sharing
		if sharing == 0 && c.Auto {
			sharing = 1
		}
		if sharing < shareManual || sharing > shareSend {
			sharing = shareManual
		}
		restart := !d.watching || receives(sharing) != receives(d.config.Sharing)
		d.config.Sharing = sharing
		saveErr := save(path, d.config)
		d.auto = sends(sharing)
		if restart {
			d.startWatch()
		}
		if saveErr != nil {
			d.status(T("자동 공유 설정을 저장하지 못했습니다. 앱을 다시 실행하면 이전 설정으로 돌아갑니다"))
			return
		}
		d.status(T([]string{"자동 공유 꺼짐", "자동 받기 켜짐", "자동 보내기와 받기 켜짐", "자동 보내기 켜짐"}[sharing]))
	case "putFile":
		if d.config.Mode == "" {
			d.status(T("먼저 허브를 설정하세요"))
			return
		}
		if strings.TrimSpace(c.Path) == "" {
			return
		}
		h, cred := d.hub, d.config.Cred
		go d.sendFile(ctx, d.begin(ctx, filepath.Base(c.Path), true), h, cred, c.Path, c.Target)
	case "getFile":
		if d.config.Mode == "" {
			d.status(T("먼저 허브를 설정하세요"))
			return
		}
		h, cred := d.hub, d.config.Cred
		go d.receiveFile(d.begin(ctx, "", false), h, cred, c.ItemID)
	case "openLink":
		if d.config.Mode == "" {
			d.status(T("먼저 허브를 설정하세요"))
			return
		}
		if _, err := perform(ctx, d.hub, d.config.Cred, Request{Op: "openLink", Text: c.Text, Target: c.Target}); err != nil {
			d.failure(ctx, err)
			return
		}
		d.status(T("원격 기기 브라우저로 링크를 보냈습니다"))
		d.emitHistory(ctx, d.hub, d.config.Cred)
	case "checkUpdate":
		go d.checkUpdate(false)
	case "installUpdate":
		go d.installUpdate()
	case "history":
		if d.config.Mode == "" {
			return
		}
		d.emitHistory(ctx, d.hub, d.config.Cred)
	case "clearHistory":
		if d.config.Mode == "" {
			return
		}
		if _, err := perform(ctx, d.hub, d.config.Cred, Request{Op: "clearHistory"}); err != nil {
			d.failure(ctx, err)
			return
		}
		d.event(Event{Kind: "history", History: []HistoryItem{}})
		d.status(T("최근 공유 기록을 모두 비웠습니다"))
	case "get", "put", "putImage", "check":
		if d.config.Mode == "" {
			d.status(T("먼저 허브를 설정하세요"))
			return
		}
		if c.Auto && !d.auto {
			return
		}
		if c.Op == "put" && !validText(c.Text) {
			d.status(T("64 KiB 이하의 텍스트만 보낼 수 있습니다"))
			return
		}
		if c.Op == "putImage" && (len(c.Image) == 0 || len(c.Image) > MaxImage) {
			d.status(T("16 MiB 이하의 이미지만 보낼 수 있습니다"))
			return
		}
		op := c.Op
		if op == "check" {
			op = "watch"
		}
		req := Request{Op: op, Text: c.Text, ItemID: c.ItemID, Images: true}
		if c.Op == "putImage" {
			req.Text = ""
			req.Image = c.Image
			req.Size = len(c.Image)
		}
		res, err := perform(ctx, d.hub, d.config.Cred, req)
		if err != nil {
			d.failure(ctx, err)
			return
		}
		switch c.Op {
		case "get":
			d.event(Event{Kind: "clip", Value: res.Text, Image: res.Image})
		case "put":
			d.status(T("공유 완료 · 2분간 수신 가능"))
			d.emitHistory(ctx, d.hub, d.config.Cred)
		case "putImage":
			d.status(T("이미지 공유 완료 · 2분간 수신 가능"))
			d.emitHistory(ctx, d.hub, d.config.Cred)
		case "check":
			d.status(T("허브 연결됨"))
			d.emitHistory(ctx, d.hub, d.config.Cred)
		}
	}
}

func (d *Desktop) watch(ctx context.Context, h *hub, cred Credentials, receive bool) {
	after, lost := "", false
	for ctx.Err() == nil {
		out, err := perform(ctx, h, cred, Request{Op: "watch", After: after, Images: receive})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !lost {
				d.event(Event{Kind: "link", Value: "lost"})
				d.failure(ctx, err)
			}
			lost = true // Keep after: the hub still holds what was shared meanwhile.
			select {
			case <-ctx.Done():
			case <-time.After(4 * time.Second):
			}
			continue
		}
		if after == "" || lost {
			d.event(Event{Kind: "link", Value: "connected"})
			d.emitHistory(ctx, h, cred)
		}
		lost = false
		changed := after != "" && after != out.ID
		if receive {
			switch {
			case out.OpenURL != "" && isHTTPURL(out.OpenURL):
				d.event(Event{Kind: "openLink", Value: out.OpenURL, From: out.From})
			case out.File != nil:
				go d.autoReceiveFile(d.begin(ctx, out.File.Name, false), h, cred, out.File.ID)
			case validText(out.Text) || len(out.Image) > 0:
				d.event(Event{Kind: "autoClip", Value: out.Text, Image: out.Image, From: out.From})
			}
		}
		after = out.ID
		if changed {
			d.emitHistory(ctx, h, cred)
		}
	}
}

func NewDesktop(emit func(Event)) *Desktop {
	dir, err := os.UserConfigDir()
	if err != nil {
		panic("사용자 설정 폴더를 열 수 없습니다")
	}
	d := &Desktop{dir: filepath.Join(dir, "ClipBridge"), wake: make(chan struct{}, 1), emit: emit}
	go func() {
		for {
			d.handle(d.next())
		}
	}()
	go d.watchUpdates()
	return d
}

// Do queues a command without blocking. Only content that piles up behind a slow hub
// is refused; a change of connection or settings always takes effect.
func (d *Desktop) Do(c Command) {
	if c.Op == "cancelTransfers" {
		d.cancelTransfers()
		return
	}
	if c.Op == "reset" {
		d.disconnect() // Don't wait for the command that is running now.
	}
	if !d.enqueue(c) {
		d.status(T("처리 지연으로 요청을 건너뛰었습니다"))
	}
}

const maxQueuedContent = 16

func isContent(op string) bool {
	switch op {
	case "put", "putImage", "get", "check", "openLink":
		return true
	}
	return false
}

func (d *Desktop) enqueue(c Command) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case c.Op == "reset": // What waits for the old hub must not reach it, or the next one.
		d.queue = slices.DeleteFunc(d.queue, func(q Command) bool {
			switch q.Op {
			case "init", "hub", "pair", "revoke", "removeDevice", "checkUpdate", "installUpdate":
				return false
			}
			return true
		})
	case c.Op == "auto" && !sends(c.Sharing):
		d.queue = slices.DeleteFunc(d.queue, func(q Command) bool { return q.Auto && isContent(q.Op) })
	case c.Op == "history":
		if slices.ContainsFunc(d.queue, func(q Command) bool { return q.Op == "history" }) {
			return true
		}
	case isContent(c.Op):
		waiting := 0
		for _, q := range d.queue {
			if isContent(q.Op) {
				waiting++
			}
		}
		if waiting >= maxQueuedContent {
			return false
		}
	}
	d.queue = append(d.queue, c)
	select {
	case d.wake <- struct{}{}:
	default:
	}
	return true
}

// next waits for a command. Only one goroutine may call it.
func (d *Desktop) next() Command {
	for {
		d.mu.Lock()
		if len(d.queue) > 0 {
			c := d.queue[0]
			d.queue = slices.Delete(d.queue, 0, 1)
			d.mu.Unlock()
			return c
		}
		d.mu.Unlock()
		<-d.wake
	}
}
