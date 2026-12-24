package core

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	Devices []DeviceInfo  `json:"devices,omitempty"`
	Kind    string        `json:"kind"`
	Value   string        `json:"value"`
	Host    string        `json:"host"`
	Count   int           `json:"count"`
	Sharing int           `json:"sharing"`
	From    string        `json:"from,omitempty"`
}

// Sharing modes, stored in desktop.json and used by every client UI.
const (
	shareManual = iota
	shareReceive
	shareBoth
	shareSend
)

func receives(mode int) bool { return mode == shareReceive || mode == shareBoth }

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
	dir        string
	downloads  string
	config     prefs
	hub        *hub
	generation atomic.Uint64
	auto       bool
	watching   bool
	actions    chan Command
	emit       func(Event)
	writes     sync.Mutex
	sending    sync.Mutex
	updating   sync.Mutex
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
func (d *Desktop) failure(err error) {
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
func (d *Desktop) emitHistory(h *hub, cred Credentials) {
	if res, err := perform(h, cred, Request{Op: "history"}); err == nil {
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
func (d *Desktop) sendFile(h *hub, cred Credentials, path, target string) {
	d.sending.Lock()
	defer d.sending.Unlock()
	d.status(T("파일 전송 중 · ") + filepath.Base(path))
	var info FileInfo
	var err error
	if h != nil {
		info, err = h.storeLocalFile(path, target)
	} else {
		info, err = uploadFileClient(cred, path, target)
	}
	if err != nil {
		d.failure(err)
		return
	}
	d.status(fmt.Sprintf(T("파일 전송 완료 · %s (%s)"), info.Name, humanBytes(info.Size)))
	d.emitHistory(h, cred)
}

func (d *Desktop) receiveFile(h *hub, cred Credentials, id string) {
	dir, err := d.resolveDownloads()
	if err != nil {
		d.failure(err)
		return
	}
	saved, _, err := downloadFileToDir(h, cred, id, dir)
	if err != nil {
		d.failure(err)
		return
	}
	markReceived(saved)
	d.event(Event{Kind: "fileSaved", Value: saved})
	d.status(T("파일 저장 완료 · ") + filepath.Base(saved))
}

// The hub connection is watched in every mode so that its state and the history
// stay current. Content is applied only while automatic receiving is on.
func (d *Desktop) startWatch() {
	g := d.generation.Add(1)
	d.watching = true
	d.auto = d.config.Sharing > shareManual
	go d.watch(d.hub, d.config.Cred, g, receives(d.config.Sharing))
}

func (d *Desktop) handle(c Command) {
	path := filepath.Join(d.dir, "desktop.json")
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
		if d.hub.revoke() != nil {
			d.status(T("연결 해제 저장 실패"))
			return
		}
		d.event(Event{Kind: "paired"})
		d.event(Event{Kind: "history", History: []HistoryItem{}})
		d.status(T("모든 기기 연결을 해제했습니다"))
	case "reset":
		d.auto, d.watching = false, false
		d.generation.Add(1)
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
		cred, err := pair(strings.TrimSpace(c.Host), c.Code)
		if err != nil {
			d.failure(err)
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
		_ = save(path, d.config)
		d.auto = sharing > shareManual
		if restart {
			d.startWatch()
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
		go d.sendFile(h, cred, c.Path, c.Target)
	case "getFile":
		if d.config.Mode == "" {
			d.status(T("먼저 허브를 설정하세요"))
			return
		}
		h, cred := d.hub, d.config.Cred
		go d.receiveFile(h, cred, c.ItemID)
	case "openLink":
		if d.config.Mode == "" {
			d.status(T("먼저 허브를 설정하세요"))
			return
		}
		if _, err := perform(d.hub, d.config.Cred, Request{Op: "openLink", Text: c.Text, Target: c.Target}); err != nil {
			d.failure(err)
			return
		}
		d.status(T("원격 기기 브라우저로 링크를 보냈습니다"))
		d.emitHistory(d.hub, d.config.Cred)
	case "checkUpdate":
		go d.checkUpdate(false)
	case "installUpdate":
		go d.installUpdate()
	case "history":
		if d.config.Mode == "" {
			return
		}
		d.emitHistory(d.hub, d.config.Cred)
	case "clearHistory":
		if d.config.Mode == "" {
			return
		}
		if _, err := perform(d.hub, d.config.Cred, Request{Op: "clearHistory"}); err != nil {
			d.failure(err)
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
		res, err := perform(d.hub, d.config.Cred, req)
		if err != nil {
			d.failure(err)
			return
		}
		switch c.Op {
		case "get":
			d.event(Event{Kind: "clip", Value: res.Text, Image: res.Image})
		case "put":
			d.status(T("공유 완료 · 2분간 수신 가능"))
			d.emitHistory(d.hub, d.config.Cred)
		case "putImage":
			d.status(T("이미지 공유 완료 · 2분간 수신 가능"))
			d.emitHistory(d.hub, d.config.Cred)
		case "check":
			d.status(T("허브 연결됨"))
			d.emitHistory(d.hub, d.config.Cred)
		}
	}
}

func (d *Desktop) watch(h *hub, cred Credentials, g uint64, receive bool) {
	after, lost := "", false
	for d.generation.Load() == g {
		out, err := perform(h, cred, Request{Op: "watch", After: after, Images: receive})
		if d.generation.Load() != g {
			return
		}
		if err != nil {
			if !lost {
				d.event(Event{Kind: "link", Value: "lost"})
				d.failure(err)
			}
			lost = true // Keep after: the hub still holds what was shared meanwhile.
			time.Sleep(4 * time.Second)
			continue
		}
		if after == "" || lost {
			d.event(Event{Kind: "link", Value: "connected"})
			d.emitHistory(h, cred)
		}
		lost = false
		changed := after != "" && after != out.ID
		if receive {
			switch {
			case out.OpenURL != "" && isHTTPURL(out.OpenURL):
				d.event(Event{Kind: "openLink", Value: out.OpenURL, From: out.From})
			case out.File != nil:
				d.receiveFile(h, cred, out.File.ID)
			case validText(out.Text) || len(out.Image) > 0:
				d.event(Event{Kind: "autoClip", Value: out.Text, Image: out.Image, From: out.From})
			}
		}
		after = out.ID
		if changed {
			d.emitHistory(h, cred)
		}
	}
}

func NewDesktop(emit func(Event)) *Desktop {
	dir, err := os.UserConfigDir()
	if err != nil {
		panic("사용자 설정 폴더를 열 수 없습니다")
	}
	d := &Desktop{dir: filepath.Join(dir, "ClipBridge"), actions: make(chan Command, 16), emit: emit}
	go func() {
		for c := range d.actions {
			d.handle(c)
		}
	}()
	go d.watchUpdates()
	return d
}

func (d *Desktop) Do(c Command) {
	select {
	case d.actions <- c:
	default:
		if c.Op == "putFile" { // Never drop part of a multi-file selection.
			go func() { d.actions <- c }()
			return
		}
		d.status(T("처리 지연으로 요청을 건너뛰었습니다"))
	}
}
