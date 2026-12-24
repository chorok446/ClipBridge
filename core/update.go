package core

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed VERSION
var rawVersion string

// Version is the single source for every platform; build scripts read the same file.
var Version = strings.TrimSpace(rawVersion)

const (
	releases       = "https://github.com/chorok446/ClipBridge/releases"
	updateInterval = 6 * time.Hour
	maxUpdate      = 200 << 20
)

// UpdateKey is the public half of the key on the maintainer's Mac (see script/sign).
// GitHub never holds the private half, so access to the account is not enough to
// ship an update. Changing it locks out apps that carry the old key.
const UpdateKey = "KdClUfbOAV2n8GAZpJXtUj80jNbBhadZ88ZukiYZY7w="

// UpdateMessage binds the checksums to one version: an old signed list cannot be
// offered again as a newer release.
func UpdateMessage(tag string, sums []byte) []byte {
	return append([]byte("ClipBridge update "+tag+"\n"), sums...)
}

func VerifyUpdate(key, tag string, sums, signature []byte) bool {
	public, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	return err == nil && ed25519.Verify(public, UpdateMessage(tag, sums), raw)
}

var errNoRelease = errors.New("공개된 릴리스가 없습니다")

type updater struct {
	base   string
	key    string
	client *http.Client
}

func newUpdater() updater {
	return updater{releases, UpdateKey, &http.Client{Timeout: 10 * time.Minute}}
}

func parseVersion(s string) (v [3]int, ok bool) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return v, false
		}
		v[i] = int(n)
	}
	return v, true
}

func newer(candidate, current string) bool {
	a, okA := parseVersion(candidate)
	b, okB := parseVersion(current)
	if !okA || !okB {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func (u updater) open(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusNotFound {
		res.Body.Close()
		return nil, errNoRelease
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf(T("업데이트 서버 응답 %d"), res.StatusCode)
	}
	return res.Body, nil
}

func (u updater) read(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	body, err := u.open(ctx, url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, 1<<20))
}

// latest reads the tag from the redirect of the "latest release" page. The REST API
// allows only 60 anonymous requests an hour per IP, shared with every other tool.
func (u updater) latest() (string, error) {
	client := *u.client
	client.Timeout = 20 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Get(u.base + "/latest")
	if err != nil {
		return "", err
	}
	res.Body.Close()
	tag, ok := strings.CutPrefix(res.Header.Get("Location"), u.base+"/tag/")
	if _, valid := parseVersion(tag); !ok || !valid {
		return "", errNoRelease
	}
	return tag, nil
}

// download stores a release asset in dir after checking the signed checksum list.
func (u updater) download(tag, name, dir string) (string, error) {
	page := u.base + "/download/" + tag + "/"
	sums, err := u.read(page + "SHA256SUMS.txt")
	if err != nil {
		return "", err
	}
	signature, err := u.read(page + "SHA256SUMS.txt.sig")
	if err != nil && !errors.Is(err, errNoRelease) { // A missing file fails the check below.
		return "", err
	}
	if !VerifyUpdate(u.key, tag, sums, signature) {
		return "", errors.New("업데이트 서명이 올바르지 않아 설치하지 않았습니다")
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = strings.ToLower(f[0])
		}
	}
	if len(want) != 64 {
		return "", errors.New("업데이트 검증 정보가 없습니다")
	}
	body, err := u.open(context.Background(), page+name)
	if err != nil {
		return "", err
	}
	defer body.Close()
	f, err := os.CreateTemp(dir, ".clipbridge-download-*")
	if err != nil {
		return "", errors.New("앱 폴더에 쓸 수 없습니다. 앱을 쓰기 가능한 폴더로 옮긴 뒤 다시 시도하세요")
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(body, maxUpdate+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil || n > maxUpdate || hex.EncodeToString(hash.Sum(nil)) != want {
		os.Remove(f.Name())
		if copyErr != nil {
			return "", copyErr
		}
		return "", errors.New("업데이트 파일 검증에 실패해 설치하지 않았습니다")
	}
	return f.Name(), nil
}

// swap puts replacement at target and leaves the previous version at backup.
func swap(target, replacement, backup string) error {
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(replacement, target); err != nil {
		if undo := os.Rename(backup, target); undo != nil {
			return errors.Join(err, undo)
		}
		return err
	}
	return nil
}

// installApp replaces a macOS bundle. Running processes keep their open files.
func (u updater) installApp(tag, app string) error {
	if filepath.Ext(app) != ".app" || strings.Contains(app, "/AppTranslocation/") {
		return errors.New("앱을 응용 프로그램 폴더로 옮긴 뒤 다시 실행하세요")
	}
	// Work beside the bundle so that both renames stay on one volume.
	work, err := os.MkdirTemp(filepath.Dir(app), ".clipbridge-update-*")
	if err != nil {
		return errors.New("앱 폴더에 쓸 수 없습니다. 앱을 쓰기 가능한 폴더로 옮긴 뒤 다시 시도하세요")
	}
	archive, err := u.download(tag, "ClipBridge-macOS.zip", work)
	if err != nil {
		os.RemoveAll(work)
		return err
	}
	fresh := filepath.Join(work, "ClipBridge.app")
	for _, args := range [][]string{
		{"/usr/bin/ditto", "-x", "-k", archive, work},
		{"/usr/bin/codesign", "--verify", "--deep", "--strict", fresh},
	} {
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			os.RemoveAll(work)
			return fmt.Errorf(T("새 앱을 준비하지 못했습니다: %s"), bytes.TrimSpace(out))
		}
	}
	backup := filepath.Join(work, "previous.app")
	if err := swap(app, fresh, backup); err != nil {
		if _, statErr := os.Stat(app); statErr == nil {
			os.RemoveAll(work) // Otherwise work holds the only copy of the app.
		}
		return err
	}
	os.RemoveAll(work)
	return nil
}

// installExe replaces a running Windows executable, which may be renamed but not deleted.
func (u updater) installExe(tag, exe string) error {
	fresh, err := u.download(tag, "ClipBridge.exe", filepath.Dir(exe))
	if err != nil {
		return err
	}
	defer os.Remove(fresh)
	os.Remove(exe + ".old")
	return swap(exe, fresh, exe+".old")
}

// CleanUpdate removes the executable left behind by installExe once it has exited.
func CleanUpdate() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	for i := 0; i < 20; i++ {
		if err := os.Remove(exe + ".old"); err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(time.Second)
	}
}

func (d *Desktop) checkUpdate(quiet bool) {
	tag, err := newUpdater().latest()
	switch {
	case err != nil:
		if !quiet {
			d.updateFailure(err)
		}
	case newer(tag, Version):
		d.event(Event{Kind: "update", Value: strings.TrimPrefix(tag, "v")})
	case !quiet:
		d.status(T("최신 버전입니다 · ") + Version)
	}
}

func (d *Desktop) updateFailure(err error) {
	if errors.Is(err, errNoRelease) {
		d.status(T("업데이트 확인 실패 · ") + T(err.Error()))
		return
	}
	var netErr interface{ Timeout() bool }
	if errors.As(err, &netErr) {
		d.status(T("업데이트 서버에 연결할 수 없습니다. 인터넷 연결을 확인하세요"))
		return
	}
	d.status(T("업데이트 실패 · ") + T(err.Error()))
}

func (d *Desktop) installUpdate() {
	if !d.updating.TryLock() {
		return
	}
	defer d.updating.Unlock()
	defer d.event(Event{Kind: "updateIdle"})
	u := newUpdater()
	tag, err := u.latest()
	if err != nil {
		d.updateFailure(err)
		return
	}
	if !newer(tag, Version) {
		d.status(T("최신 버전입니다 · ") + Version)
		return
	}
	d.status(T("업데이트 내려받는 중 · ") + tag)
	path, err := os.Executable()
	if err == nil {
		switch runtime.GOOS {
		case "darwin": // ClipBridge.app/Contents/Helpers/clipbridge-core
			path = filepath.Dir(filepath.Dir(filepath.Dir(path)))
			err = u.installApp(tag, path)
		case "windows":
			err = u.installExe(tag, path)
		default:
			err = errors.New("이 운영체제는 자동 업데이트를 지원하지 않습니다")
		}
	}
	if err != nil {
		d.updateFailure(err)
		return
	}
	d.event(Event{Kind: "updateInstalled", Value: path})
}

func (d *Desktop) watchUpdates() {
	time.Sleep(10 * time.Second)
	for {
		d.checkUpdate(true)
		time.Sleep(updateInterval)
	}
}
