package core

import (
	"bytes"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testHub(t *testing.T) (*hub, string) {
	t.Helper()
	h, err := startHub(filepath.Join(t.TempDir(), "hub.json"), "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.stop)
	return h, h.listener.Addr().String()
}
func connect(t *testing.T, h *hub, addr string) Credentials {
	t.Helper()
	s := strings.ReplaceAll(h.invite(), "-", "")
	req := Request{Op: "pair", Code: s[16:]}
	if _, _, err := exchange(addr, strings.Repeat("0", 16), req); err == nil {
		t.Fatal("wrong pin allowed")
	}
	r, pin, err := exchange(addr, s[:16], req)
	if err != nil || len(r.Token) != 52 {
		t.Fatalf("pairing: %v", err)
	}
	if _, _, err = exchange(addr, s[:16], req); err == nil {
		t.Fatal("invitation reused")
	}
	return Credentials{addr, pin, r.Token}
}
func (c Credentials) send(t *testing.T, r Request) Reply {
	t.Helper()
	r.Token = c.Token
	res, _, err := exchange(c.Host, c.Pin, r)
	if err != nil {
		t.Fatal(err)
	}
	return res
}
func TestDesktopRoundTrip(t *testing.T) {
	h, addr := testHub(t)
	a, b := connect(t, h, addr), connect(t, h, addr)
	start := b.send(t, Request{Op: "watch"})
	if start.Text != "" {
		t.Fatal("stale clipboard")
	}
	msg := "한글 👩🏽‍💻\r\nhttps://example.org/?a=1&b=2\n"
	a.send(t, Request{Op: "put", Text: msg})
	if got := a.send(t, Request{Op: "watch", After: start.ID}); got.Text != "" {
		t.Fatal("echo")
	}
	if got := b.send(t, Request{Op: "watch", After: start.ID}); got.Text != msg {
		t.Fatal("watch")
	}
	if got := h.handle(Request{Op: "get"}, true); got.Text != msg {
		t.Fatal("local read")
	}
	if got := b.send(t, Request{Op: "watch"}); got.Text != "" {
		t.Fatal("connect replay")
	}
	h.handle(Request{Op: "put", Text: "맥 → S25"}, true)
	if b.send(t, Request{Op: "get"}).Text != "맥 → S25" {
		t.Fatal("manual read")
	}
	if err := h.revoke(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := exchange(addr, b.Pin, Request{Op: "get", Token: b.Token}); err == nil {
		t.Fatal("revoked access")
	}
}
func TestLongPollAndRestart(t *testing.T) {
	h, addr := testHub(t)
	a := connect(t, h, addr)
	prev := h.handle(Request{Op: "watch"}, true)
	r := make(chan Reply)
	go func() { r <- h.handle(Request{Op: "watch", After: prev.ID}, true) }()
	time.Sleep(10 * time.Millisecond)
	a.send(t, Request{Op: "put", Text: "새 문장"})
	select {
	case got := <-r:
		if got.Text != "새 문장" {
			t.Fatal("missing change")
		}
	case <-time.After(time.Second):
		t.Fatal("no wakeup")
	}
	h.stop()
	next, err := startHub(h.path, "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer next.stop()
	a.Host = next.listener.Addr().String()
	if a.send(t, Request{Op: "watch"}).ID == "" || next.handle(Request{Op: "get"}, true).Error == "" {
		t.Fatal("restart retained content or lost auth")
	}
}
func TestValidation(t *testing.T) {
	h, _ := testHub(t)
	h.invite()
	code := h.code
	for i := 0; i < 5; i++ {
		h.handle(Request{Op: "pair", Code: "x"}, false)
	}
	if h.handle(Request{Op: "pair", Code: code}, false).Error == "" {
		t.Fatal("attempts unlimited")
	}
	h.invite()
	h.until = time.Now().Add(-time.Second)
	if h.handle(Request{Op: "pair", Code: h.code}, false).Error == "" {
		t.Fatal("expiry")
	}
	if h.handle(Request{Op: "put", Text: "x"}, false).Error == "" {
		t.Fatal("anonymous write")
	}
	for _, s := range []string{"", "bad\x00", strings.Repeat("한", 22000)} {
		if h.handle(Request{Op: "put", Text: s}, true).Error == "" {
			t.Fatal("invalid text")
		}
	}
	if readPacket(bytes.NewReader([]byte{0x7f, 0xff, 0xff, 0xff}), &Request{}) == nil {
		t.Fatal("size")
	}
	if _, err := address("8.8.8.8"); err == nil {
		t.Fatal("public host")
	}
}

func TestSleepExpiry(t *testing.T) {
	h, _ := testHub(t)
	h.handle(Request{Op: "put", Text: "private"}, true)
	h.mu.Lock()
	h.itemUntil = time.Now().UTC().Add(-time.Second)
	h.mu.Unlock()
	if h.handle(Request{Op: "get"}, true).Text != "" {
		t.Fatal("expired read")
	}
}

func TestClipboardHistory(t *testing.T) {
	h, addr := testHub(t)
	a, b := connect(t, h, addr), connect(t, h, addr)
	first := a.send(t, Request{Op: "put", Text: "첫 번째 메모"})
	second := a.send(t, Request{Op: "put", Text: "https://example.org/docs"})
	// Duplicate top entry should update ID without duplicating list count.
	second = a.send(t, Request{Op: "put", Text: "https://example.org/docs"})

	hist := b.send(t, Request{Op: "history"}).History
	if len(hist) != 2 || hist[0].ID != second.ID || hist[0].Kind != "link" || hist[1].ID != first.ID || hist[1].Kind != "text" {
		t.Fatalf("unexpected history list: %+v", hist)
	}
	// Active slot has second item, but b can restore first item by ItemID even after active slot expires.
	h.mu.Lock()
	h.itemUntil = time.Now().UTC().Add(-time.Minute)
	h.mu.Unlock()
	if got := b.send(t, Request{Op: "get", ItemID: first.ID}); got.Text != "첫 번째 메모" {
		t.Fatalf("restore history item failed: %+v", got)
	}
	b.send(t, Request{Op: "clearHistory"})
	if len(a.send(t, Request{Op: "history"}).History) != 0 {
		t.Fatal("history not cleared")
	}
}

func TestUniversalLinkAndDeviceTargeting(t *testing.T) {
	h, addr := testHub(t)
	phone, win := connect(t, h, addr), connect(t, h, addr)
	phone.send(t, Request{Op: "devices", Device: "Galaxy S25"})
	win.send(t, Request{Op: "devices", Device: "Windows Desktop"})

	devs := phone.send(t, Request{Op: "devices", Device: "Galaxy S25"}).Devices
	var winID string
	hasHub := false
	for _, d := range devs {
		if d.ID == "hub" {
			hasHub = true
		}
		if d.Name == "Windows Desktop" {
			winID = d.ID
		}
	}
	if !hasHub || winID == "" {
		t.Fatalf("missing expected target devices: %+v", devs)
	}

	// Reject dangerous non-HTTP schemes
	if _, _, err := exchange(addr, phone.Pin, Request{Op: "openLink", Token: phone.Token, Text: "javascript:alert(1)"}); err == nil {
		t.Fatal("unsafe scheme accepted")
	}
	if _, _, err := exchange(addr, phone.Pin, Request{Op: "openLink", Token: phone.Token, Text: "file:///etc/passwd"}); err == nil {
		t.Fatal("file scheme accepted")
	}

	// Targeted link to Windows ONLY: Windows receives it, Hub ("local") does NOT.
	hubStart := h.handle(Request{Op: "watch"}, true).ID
	winStart := win.send(t, Request{Op: "watch"}).ID
	phone.send(t, Request{Op: "openLink", Text: "문서 보기 https://example.org/page?x=1", Target: winID})

	if hubWatch := h.handle(Request{Op: "watch", After: hubStart}, true); hubWatch.OpenURL != "" {
		t.Fatalf("hub should not receive link targeted at Windows: %+v", hubWatch)
	}
	winWatch := win.send(t, Request{Op: "watch", After: winStart})
	if winWatch.OpenURL != "https://example.org/page?x=1" {
		t.Fatalf("Windows missed targeted link: %+v", winWatch)
	}
}

func TestLinksCannotCarryArguments(t *testing.T) {
	for _, bad := range []string{`https://a.kr/"--flag`, `https://a.kr/\x`, "https://a.kr/`x`", "https://a.kr/<x>", "https://a.kr/\x01", "file:///etc/passwd", "javascript:alert(1)", "https:///x"} {
		if isHTTPURL(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, good := range []string{"https://a.kr/?q=1&b=%22x%22#top", "http://192.168.0.1:8080/a(b)", "https://한글.kr/경로"} {
		if !isHTTPURL(good) {
			t.Errorf("rejected %q", good)
		}
	}
}

func TestOneAddressCannotHoldEverySlot(t *testing.T) {
	h, addr := testHub(t)
	client := connect(t, h, addr)
	idle := []net.Conn{}
	for i := 0; i < 40; i++ {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		idle = append(idle, c)
	}
	time.Sleep(200 * time.Millisecond)
	open := 0
	for _, c := range idle {
		c.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
		if _, err := c.Read(make([]byte, 1)); err != nil {
			if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
				open++
			}
		}
		c.Close()
	}
	if open > 16 {
		t.Fatalf("one address held %d connections", open)
	}
	time.Sleep(200 * time.Millisecond)
	client.send(t, Request{Op: "watch"}) // Slots are returned.
}
