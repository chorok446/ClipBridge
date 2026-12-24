package core

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Command struct {
	Op   string `json:"op"`
	Host string `json:"host"`
	Code string `json:"code"`
	Text string `json:"text"`
	Auto bool   `json:"auto"`
}

type Event struct {
	Image []byte `json:"image,omitempty"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Host  string `json:"host"`
	Count int    `json:"count"`
}

type prefs struct {
	Mode string
	Cred Credentials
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
	config     prefs
	hub        *hub
	generation atomic.Uint64
	auto       bool
	actions    chan Command
	emit       func(Event)
	writes     sync.Mutex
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
		d.status(errPin.Error())
	} else if errors.As(err, &netErr) {
		d.status("허브에 연결할 수 없습니다. IP와 네트워크를 확인하세요")
	} else {
		d.status(err.Error())
	}
}

func (d *Desktop) show() {
	e := Event{Kind: "mode", Value: d.config.Mode, Host: d.config.Cred.Host}
	if d.hub != nil {
		e.Host = hosts()
		e.Count = d.hub.count()
	}
	d.event(e)
}

func (d *Desktop) handle(c Command) {
	path := filepath.Join(d.dir, "desktop.json")
	switch c.Op {
	case "init":
		var p prefs
		if err := load(path, &p); err != nil && !os.IsNotExist(err) {
			d.status("설정 파일을 읽을 수 없습니다")
			return
		}
		if p.Mode == "hub" {
			d.handle(Command{Op: "hub"})
			return
		}
		d.config = p
		d.show()
		if p.Mode == "client" {
			d.handle(Command{Op: "check"})
		}
	case "hub":
		if d.hub != nil {
			d.show()
			return
		}
		h, err := startHub(filepath.Join(d.dir, "identity.json"), ":"+Port, func(n int) { d.event(Event{Kind: "paired", Count: n}) })
		if err != nil {
			d.status("허브를 시작할 수 없습니다. 포트 48321 또는 설정 폴더를 확인하세요")
			return
		}
		next := prefs{Mode: "hub"}
		if save(path, next) != nil {
			h.stop()
			d.status("설정을 저장할 수 없습니다")
			return
		}
		d.hub, d.config = h, next
		d.show()
		d.status("허브 실행 중 · 수동 공유")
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
			d.status("연결 해제 저장 실패")
			return
		}
		d.event(Event{Kind: "paired"})
		d.status("모든 기기 연결을 해제했습니다")
	case "reset":
		d.auto = false
		d.generation.Add(1)
		if d.hub != nil {
			d.hub.stop()
			d.hub = nil
		}
		d.config = prefs{}
		d.show()
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			d.status("설정을 삭제하지 못했습니다")
			return
		}
		d.status("연결 중지")
	case "pair":
		if d.config.Mode != "" {
			return
		}
		d.status("허브 확인 중…")
		cred, err := pair(strings.TrimSpace(c.Host), c.Code)
		if err != nil {
			d.failure(err)
			return
		}
		next := prefs{"client", cred}
		if save(path, next) != nil {
			d.status("설정을 저장할 수 없습니다")
			return
		}
		d.config = next
		d.show()
		d.status("연결 완료 · 수동 공유")
	case "auto":
		if d.config.Mode == "" {
			return
		}
		g := d.generation.Add(1)
		d.auto = c.Auto
		if !d.auto {
			d.status("자동 공유 중지 · 수동 공유 가능")
			return
		}
		d.status("자동 공유 연결 중…")
		go d.watch(d.hub, d.config.Cred, g)
	case "get", "put", "check":
		if d.config.Mode == "" {
			d.status("먼저 허브를 설정하세요")
			return
		}
		if c.Auto && !d.auto {
			return
		}
		if c.Op == "put" && !validText(c.Text) {
			d.status("64 KiB 이하의 텍스트만 보낼 수 있습니다")
			return
		}
		op := c.Op
		if op == "check" {
			op = "watch"
		}
		res, err := perform(d.hub, d.config.Cred, Request{Op: op, Text: c.Text, Images: true})
		if err != nil {
			d.failure(err)
			return
		}
		switch c.Op {
		case "get":
			d.event(Event{Kind: "clip", Value: res.Text, Image: res.Image})
		case "put":
			d.status("공유 완료 · 2분간 수신 가능")
		case "check":
			d.status("허브 연결됨 · 수동 공유")
		}
	}
}

func (d *Desktop) watch(h *hub, cred Credentials, g uint64) {
	after := ""
	for d.generation.Load() == g {
		out, err := perform(h, cred, Request{Op: "watch", After: after, Images: true})
		if d.generation.Load() != g {
			return
		}
		if err != nil {
			d.status("자동 공유 연결 끊김 · 다시 시도 중")
			after = ""
			time.Sleep(4 * time.Second)
			continue
		}
		if after == "" {
			d.status("자동 수신 연결됨 · 새 항목부터 적용")
		}
		if validText(out.Text) || len(out.Image) > 0 {
			d.event(Event{Kind: "autoClip", Value: out.Text, Image: out.Image})
		}
		after = out.ID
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
	return d
}

func (d *Desktop) Do(c Command) {
	select {
	case d.actions <- c:
	default:
		d.status("처리 지연으로 요청을 건너뛰었습니다")
	}
}
