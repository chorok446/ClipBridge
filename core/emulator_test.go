//go:build emulator

package core

import (
	"bytes"
	"image"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Temporary loopback hub for an isolated Android emulator. Only synthetic
// test strings and the one-use invitation go in the private test directory.
func TestEmulatorHub(t *testing.T) {
	dir := os.Getenv("CLIPBRIDGE_PROBE")
	if dir == "" || !filepath.IsAbs(dir) {
		t.Skip("requires a private probe directory")
	}
	h, addr := testHub(t)
	_, port, _ := net.SplitHostPort(addr)
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("port", port)
	write("code", h.invite())
	deadline := time.Now().Add(30 * time.Minute)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(filepath.Join(dir, "request"))
		if err != nil {
			time.Sleep(150 * time.Millisecond)
			continue
		}
		os.Remove(filepath.Join(dir, "request"))
		switch strings.TrimSpace(string(b)) {
		case "invite":
			write("code", h.invite())
		case "image":
			out := h.handle(Request{Op: "get", Images: true}, true)
			if len(out.Image) > 0 {
				write("received.img", string(out.Image))
				write("reply", "image "+out.ID)
			} else {
				write("reply", "no image")
			}
		case "check":
			out := h.handle(Request{Op: "get"}, true)
			write("reply", out.Text+"|"+out.ID+"|"+out.Error)
		case "send":
			h.handle(Request{Op: "put", Text: "Desktop to Android ✅"}, true)
		case "link":
			h.handle(Request{Op: "openLink", Text: "https://example.org/travel"}, true)
		case "file":
			if _, err := h.storeFileFromReader("local", "회의 자료.pdf", "", 2400000, strings.NewReader(strings.Repeat("x", 2400000))); err != nil {
				t.Fatal(err)
			}
		case "picture":
			var b bytes.Buffer
			if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 300, 200))); err != nil {
				t.Fatal(err)
			}
			h.handle(Request{Op: "putImage", Image: b.Bytes(), Size: b.Len()}, true)
		case "files":
			names := ""
			h.mu.Lock()
			for _, f := range h.files {
				names += f.info.Name + " " + humanBytes(f.info.Size) + "\n"
			}
			h.mu.Unlock()
			write("reply", names)
		case "remove":
			for _, dev := range h.handle(Request{Op: "devices"}, true).Devices {
				if _, err := h.remove(dev.ID); err != nil {
					t.Fatal(err)
				}
			}
		case "clear":
			h.mu.Lock()
			h.clear()
			h.mu.Unlock()
		case "done":
			return
		}
	}
}
