package core

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSanitizeAndSaveUniqueFile(t *testing.T) {
	for raw, want := range map[string]string{
		"../../etc/passwd":   "passwd",
		`C:\temp\report.pdf`: "report.pdf",
		"CON.txt":            "file_CON.txt",
		"con.tar.gz":         "file_con.tar.gz",
		"photo\u202egpj.exe": "photogpj.exe",
		"a.":                 "a",
		"bad:name?.zip":      "bad_name_.zip",
		"   ...   ":          "shared-file.bin",
		"한글 문서 2026.hwpx":    "한글 문서 2026.hwpx",
	} {
		if got := SanitizeFileName(raw); got != want {
			t.Fatalf("SanitizeFileName(%q) = %q, want %q", raw, got, want)
		}
	}

	dir := t.TempDir()
	p1, err := SaveUniqueFile(dir, "../note.txt", bytes.NewReader([]byte("one")), 3)
	if err != nil || filepath.Base(p1) != "note.txt" {
		t.Fatalf("first save: %v %s", err, p1)
	}
	p2, err := SaveUniqueFile(dir, "note.txt", bytes.NewReader([]byte("two")), 3)
	if err != nil || filepath.Base(p2) != "note (1).txt" {
		t.Fatalf("collision save: %v %s", err, p2)
	}
	b1, _ := os.ReadFile(p1)
	b2, _ := os.ReadFile(p2)
	if string(b1) != "one" || string(b2) != "two" {
		t.Fatal("existing file overwritten")
	}
}

func TestUniversalDropStreamingAndTargeting(t *testing.T) {
	h, addr := testHub(t)
	sender, receiver, bystander := connect(t, h, addr), connect(t, h, addr), connect(t, h, addr)
	receiver.send(t, Request{Op: "devices", Device: "Windows PC"})
	bystander.send(t, Request{Op: "devices", Device: "MacBook Air"})

	var winID string
	for _, dev := range sender.send(t, Request{Op: "devices", Device: "Galaxy S25"}).Devices {
		if dev.Name == "Windows PC" {
			winID = dev.ID
		}
	}
	if winID == "" {
		t.Fatal("missing Windows target ID")
	}

	rxBefore := receiver.send(t, Request{Op: "watch"}).ID
	byBefore := bystander.send(t, Request{Op: "watch"}).ID

	// Upload a 1.5 MiB binary file over TLS streaming (putFile) targeted at Windows PC.
	payload := bytes.Repeat([]byte("ClipBridge-Drop-2026!"), 75000)

	conn, err := dialPinned(context.Background(), addr, sender.Pin)
	if err != nil {
		t.Fatal(err)
	}
	if err := writePacket(conn, Request{
		Op:     "putFile",
		Token:  sender.Token,
		Name:   "../../보고서:2026.pdf",
		Size:   len(payload),
		Target: winID,
	}); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	var ack Reply
	if err := readPacket(conn, &ack); err != nil || !ack.Ready {
		conn.Close()
		t.Fatalf("putFile ack: %v %+v", err, ack)
	}
	if _, err := conn.Write(payload); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	var uploaded Reply
	if err := readPacket(conn, &uploaded); err != nil || uploaded.File == nil {
		conn.Close()
		t.Fatalf("putFile reply: %v %+v", err, uploaded)
	}
	conn.Close()

	if uploaded.File.Name != "보고서_2026.pdf" || uploaded.File.Size != len(payload) {
		t.Fatalf("unexpected sanitized file meta: %+v", uploaded.File)
	}

	// Bystander (MacBook Air) should NOT get the file notification targeted at Windows PC.
	if byOut := bystander.send(t, Request{Op: "watch", After: byBefore}); byOut.File != nil {
		t.Fatalf("bystander received targeted file event: %+v", byOut)
	}

	// Targeted receiver (Windows PC) gets the file notification and streams it via getFile.
	rxOut := receiver.send(t, Request{Op: "watch", After: rxBefore})
	if rxOut.File == nil || rxOut.File.ID != uploaded.File.ID {
		t.Fatalf("receiver missed targeted file event: %+v", rxOut)
	}

	dlConn, err := dialPinned(context.Background(), addr, receiver.Pin)
	if err != nil {
		t.Fatal(err)
	}
	defer dlConn.Close()
	if err := writePacket(dlConn, Request{Op: "getFile", Token: receiver.Token, ItemID: rxOut.File.ID}); err != nil {
		t.Fatal(err)
	}
	var dlMeta Reply
	if err := readPacket(dlConn, &dlMeta); err != nil || dlMeta.Size != len(payload) {
		t.Fatalf("getFile header: %v %+v", err, dlMeta)
	}
	gotBytes := make([]byte, dlMeta.Size)
	if _, err := io.ReadFull(dlConn, gotBytes); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatal("downloaded file content mismatch")
	}
}

func TestSpoolLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	stale := filepath.Join(spoolPath(path), "upload-crashed")
	if err := os.MkdirAll(filepath.Dir(stale), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := startHub(path, "127.0.0.1:0", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("leftover spool survived restart")
	}
	src := filepath.Join(t.TempDir(), "메모.txt")
	if err := os.WriteFile(src, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := h.storeLocalFile(nil, src, "")
	if err != nil {
		t.Fatal(err)
	}
	if out := h.handle(Request{Op: "get", ItemID: info.ID}, true); out.Error == "" {
		t.Fatal("a file must not be returned as clipboard text")
	}
	if _, err := h.storeLocalFile(nil, filepath.Dir(src), ""); err == nil {
		t.Fatal("accepted a folder")
	}
	h.mu.Lock()
	h.files[0].expires = time.Now().Add(-time.Second)
	spooled := h.files[0].path
	h.pruneFiles()
	h.mu.Unlock()
	if _, err := os.Stat(spooled); !os.IsNotExist(err) {
		t.Fatal("expired file kept on disk")
	}
	h.stop()
	if _, err := os.Stat(spoolPath(path)); !os.IsNotExist(err) {
		t.Fatal("spool kept after stop")
	}
}

// More files than the action queue holds must all arrive, without blocking other commands.
func TestDesktopSendsEveryFile(t *testing.T) {
	h, _ := testHub(t)
	var mu sync.Mutex
	done := 0
	d := &Desktop{dir: t.TempDir(), hub: h, config: prefs{Mode: "hub"}, wake: make(chan struct{}, 1)}
	d.emit = func(e Event) {
		if strings.HasPrefix(e.Value, "파일 전송 완료") {
			mu.Lock()
			done++
			mu.Unlock()
		}
	}
	src := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(src, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		d.Do(Command{Op: "putFile", Path: src})
	}
	go func() {
		for {
			d.handle(d.next())
		}
	}()
	for limit := time.Now().Add(5 * time.Second); time.Now().Before(limit); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		n := done
		mu.Unlock()
		if n == 20 {
			return
		}
	}
	t.Fatalf("sent %d of 20 files", done)
}

func TestBurstOfFilesReachesSlowReceiver(t *testing.T) {
	h, addr := testHub(t)
	receiver := connect(t, h, addr)
	after := receiver.send(t, Request{Op: "watch"}).ID
	for i := 0; i < 30; i++ {
		if _, err := h.storeFileFromReader("local", "photo.jpg", "", 1, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 30; i++ {
		out := receiver.send(t, Request{Op: "watch", After: after})
		if out.File == nil {
			t.Fatalf("lost file %d", i)
		}
		if _, err := h.lookupFile("local", out.File.ID); err != nil {
			t.Fatalf("file %d: %v", i, err)
		}
		after = out.ID
	}
}

func FuzzSanitizeFileName(f *testing.F) {
	for _, s := range []string{"../x", "CON.txt", "a\u202egpj.exe", ". ", "a/b\\c:d", "0. 0" + strings.Repeat("0", 30), "0" + strings.Repeat(".", 120) + "x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		name := SanitizeFileName(raw)
		if name == "" || strings.ContainsAny(name, "/\\:\x00") || filepath.Base(name) != name || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
			t.Fatalf("%q -> %q", raw, name)
		}
	})
}

func TestReceivedFilesAreMarked(t *testing.T) {
	// The mark is set on the partial file, so it must survive the rename.
	path, err := SaveUniqueFile(t.TempDir(), "tool.command", strings.NewReader("x"), 1)
	if err != nil {
		t.Fatal(err)
	}
	switch runtime.GOOS {
	case "darwin":
		if out, err := exec.Command("/usr/bin/xattr", "-p", "com.apple.quarantine", path).Output(); err != nil || !strings.Contains(string(out), "ClipBridge") {
			t.Fatalf("not quarantined: %q %v", out, err)
		}
	case "windows":
		if b, err := os.ReadFile(path + ":Zone.Identifier"); err != nil || !strings.Contains(string(b), "ZoneId=3") {
			t.Fatalf("no mark of the web: %q %v", b, err)
		}
	}
}
