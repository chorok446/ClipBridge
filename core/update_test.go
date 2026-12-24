package core

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestVersions(t *testing.T) {
	if _, ok := parseVersion(Version); !ok {
		t.Fatalf("core/VERSION must be MAJOR.MINOR.PATCH, got %q", Version)
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v0.4.1", "0.4.0", true}, {"v0.10.0", "0.9.9", true}, {"v1.0.0", "0.99.99", true},
		{"v0.4.0", "0.4.0", false}, {"v0.3.9", "0.4.0", false},
		{"v0.5", "0.4.0", false}, {"v0.5.0-beta", "0.4.0", false}, {"", "0.4.0", false},
	} {
		if newer(c.a, c.b) != c.want {
			t.Fatalf("newer(%q, %q) != %v", c.a, c.b, c.want)
		}
	}
}

// Serves a release whose checksum list matches sums, not necessarily the files.
func fakeRelease(t *testing.T, files map[string][]byte, sums map[string][]byte) (updater, string) {
	t.Helper()
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	list := ""
	for name, data := range sums {
		sum := sha256.Sum256(data)
		list += hex.EncodeToString(sum[:]) + "  " + name + "\n"
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(private, UpdateMessage("v9.0.0", []byte(list)))
	all := map[string][]byte{"SHA256SUMS.txt": []byte(list), "SHA256SUMS.txt.sig": []byte(base64.StdEncoding.EncodeToString(signature) + "\n")}
	for name, data := range files {
		all[name] = data
	}
	for name, data := range all {
		mux.HandleFunc("/releases/download/v9.0.0/"+name, func(w http.ResponseWriter, _ *http.Request) { w.Write(data) })
	}
	mux.HandleFunc("/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", server.URL+"/releases/tag/v9.0.0")
		w.WriteHeader(http.StatusFound)
	})
	u := updater{server.URL + "/releases", base64.StdEncoding.EncodeToString(public), server.Client()}
	tag, err := u.latest()
	if err != nil || tag != "v9.0.0" {
		t.Fatalf("latest: %q %v", tag, err)
	}
	return u, tag
}

func TestInstallExe(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ClipBridge.exe")
	if err := os.WriteFile(exe, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }

	good := map[string][]byte{"ClipBridge.exe": []byte("new")}
	u, tag := fakeRelease(t, map[string][]byte{"ClipBridge.exe": []byte("tampered")}, good)
	if u.installExe(tag, exe) == nil || read(exe) != "old" {
		t.Fatal("installed a file with the wrong checksum")
	}
	u, tag = fakeRelease(t, good, nil)
	if u.installExe(tag, exe) == nil || read(exe) != "old" {
		t.Fatal("installed a file without a checksum")
	}
	u, tag = fakeRelease(t, good, good)
	stranger := u
	stranger.key = UpdateKey
	if stranger.installExe(tag, exe) == nil || read(exe) != "old" {
		t.Fatal("installed an update signed with another key")
	}
	hijacked := updater{u.base + "/elsewhere", u.key, u.client}
	if _, err := hijacked.latest(); err != errNoRelease {
		t.Fatalf("missing release: %v", err)
	}
	if err := u.installExe(tag, exe); err != nil {
		t.Fatal(err)
	}
	if read(exe) != "new" || read(exe+".old") != "old" {
		t.Fatal("executable was not replaced")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".clipbridge-*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestInstallApp(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs ditto and codesign")
	}
	bundle := func(dir, body string, sign bool) string {
		app := filepath.Join(dir, "ClipBridge.app")
		macos := filepath.Join(app, "Contents", "MacOS")
		if err := os.MkdirAll(macos, 0755); err != nil {
			t.Fatal(err)
		}
		plist := `<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>ClipBridge</string><key>CFBundleIdentifier</key><string>kr.clipbridge.test</string></dict></plist>`
		os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0644)
		os.WriteFile(filepath.Join(macos, "ClipBridge"), []byte("#!/bin/sh\necho "+body+"\n"), 0755)
		if sign {
			if out, err := exec.Command("codesign", "--force", "--sign", "-", app).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}
		return app
	}
	archive := func(app string) map[string][]byte {
		zip := filepath.Join(t.TempDir(), "a.zip")
		if out, err := exec.Command("ditto", "-c", "-k", "--keepParent", app, zip).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		b, _ := os.ReadFile(zip)
		return map[string][]byte{"ClipBridge-macOS.zip": b}
	}
	dir := t.TempDir()
	app := bundle(dir, "old", true)
	run := func() string {
		out, _ := exec.Command(filepath.Join(app, "Contents", "MacOS", "ClipBridge")).Output()
		return string(out)
	}
	unsigned := archive(bundle(t.TempDir(), "unsigned", false))
	u, tag := fakeRelease(t, unsigned, unsigned)
	if u.installApp(tag, app) == nil || run() != "old\n" {
		t.Fatal("installed a bundle without a valid signature")
	}
	fresh := archive(bundle(t.TempDir(), "new", true))
	u, tag = fakeRelease(t, fresh, fresh)
	if err := u.installApp(tag, app); err != nil {
		t.Fatal(err)
	}
	if run() != "new\n" {
		t.Fatal("bundle was not replaced")
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestUpdateSignature(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(public)
	sums := []byte("aa  ClipBridge.exe\n")
	signature := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, UpdateMessage("v1.2.3", sums))))
	if !VerifyUpdate(key, "v1.2.3", sums, append(signature, '\n')) {
		t.Fatal("rejected a valid signature")
	}
	for name, ok := range map[string]bool{
		"replayed as a newer version": VerifyUpdate(key, "v1.2.4", sums, signature),
		"changed list":                VerifyUpdate(key, "v1.2.3", []byte("bb  ClipBridge.exe\n"), signature),
		"another key":                 VerifyUpdate(UpdateKey, "v1.2.3", sums, signature),
		"no signature":                VerifyUpdate(key, "v1.2.3", sums, nil),
		"no key":                      VerifyUpdate("", "v1.2.3", sums, signature),
	} {
		if ok {
			t.Errorf("accepted: %s", name)
		}
	}
	if raw, err := base64.StdEncoding.DecodeString(UpdateKey); err != nil || len(raw) != ed25519.PublicKeySize {
		t.Fatal("UpdateKey is not an Ed25519 public key")
	}
}
