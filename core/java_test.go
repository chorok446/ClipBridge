package core

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAndroidWire(t *testing.T) {
	kotlinc := "../.tooling/kotlinc/bin/kotlinc"
	if _, err := os.Stat(kotlinc); err != nil {
		var lookErr error
		kotlinc, lookErr = exec.LookPath("kotlinc")
		if lookErr != nil {
			t.Skip("requires kotlinc")
		}
	}
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("requires JDK")
	}
	h, addr := testHub(t)
	desktop := connect(t, h, addr)
	jar := filepath.Join(t.TempDir(), "probe.jar")
	if b, err := exec.Command(kotlinc, "-jvm-target", "11", "-no-reflect", "-include-runtime", "../android/src/kr/clipbridge/Wire.kt", "../Tests/WireProbe.kt", "-d", jar).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	h.handle(Request{Op: "put", Text: "Mac에서 갤럭시 🌊"}, true)
	rev := desktop.send(t, Request{Op: "watch"}).ID
	_, port, _ := net.SplitHostPort(addr)
	c := exec.Command("java", "-jar", jar, port)
	c.Stdin = strings.NewReader(h.invite() + "\n")
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	dropped := desktop.send(t, Request{Op: "watch", After: rev})
	if dropped.File == nil || dropped.File.Name != "휴가 사진.bin" || dropped.File.Size != 20<<20 {
		t.Fatalf("Kotlin file: %+v", dropped.File)
	}
	if desktop.send(t, Request{Op: "watch", After: dropped.ID}).Text != "S25에서 Windows ✨ https://example.org" {
		t.Fatal("Kotlin put")
	}
}
