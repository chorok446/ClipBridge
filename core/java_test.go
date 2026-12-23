package core

import (
	"net"
	"os/exec"
	"strings"
	"testing"
)

func TestAndroidWire(t *testing.T) {
	if _, err := exec.LookPath("javac"); err != nil {
		t.Skip("requires JDK")
	}
	h, addr := testHub(t)
	desktop := connect(t, h, addr)
	dir := t.TempDir()
	if b, err := exec.Command("javac", "-encoding", "UTF-8", "-d", dir, "../android/src/kr/clipbridge/Wire.java", "../Tests/WireProbe.java").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	h.handle(Request{Op: "put", Text: "Mac에서 갤럭시 🌊"}, true)
	rev := desktop.send(t, Request{Op: "watch"}).ID
	_, port, _ := net.SplitHostPort(addr)
	c := exec.Command("java", "-cp", dir, "kr.clipbridge.WireProbe", port)
	c.Stdin = strings.NewReader(h.invite() + "\n")
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	if desktop.send(t, Request{Op: "watch", After: rev}).Text != "S25에서 Windows ✨ https://example.org" {
		t.Fatal("Java put")
	}
}
