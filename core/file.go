package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	MaxFile         = 100 << 20
	fileLifetime    = 10 * time.Minute
	maxSpooledFiles = 64
	maxSpooledBytes = 1 << 30
	fileTimeout     = 5 * time.Minute // 100 MiB over a slow WireGuard uplink
)

type spooledFile struct {
	info    FileInfo
	path    string
	author  string
	target  string
	expires time.Time
}

var winReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

func SanitizeFileName(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if idx := strings.LastIndexByte(s, '/'); idx >= 0 {
		s = s[idx+1:]
	}
	var b strings.Builder
	for _, r := range s {
		// Direction marks can disguise a name: "photo\u202egpj.exe" reads as "photoexe.jpg".
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			continue
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.Trim(b.String(), ". ")
	if clean == "" || clean == "." || clean == ".." {
		return "shared-file.bin"
	}
	ext := filepath.Ext(clean)
	stem := strings.TrimSuffix(clean, ext)
	if stem == "" {
		stem = "file"
	}
	if device, _, _ := strings.Cut(stem, "."); winReserved[strings.ToUpper(device)] {
		stem = "file_" + stem
	}
	extRunes := []rune(ext)
	if len(extRunes) > 20 {
		ext = string(extRunes[:20])
	}
	stemRunes := []rune(stem)
	if len(stemRunes) > 100 {
		stem = string(stemRunes[:100])
	}
	// Shortening may expose a new trailing dot or space, which Windows drops silently.
	return strings.TrimRight(stem+ext, ". ")
}

func humanBytes(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024.0*1024.0))
}

func DownloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("다운로드 폴더를 찾을 수 없습니다")
	}
	dir := filepath.Join(home, "Downloads", "ClipBridge")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

// SaveUniqueFile writes exactly expectedSize bytes to a hidden partial file and gives it
// a non-colliding name in dir only once it is complete and marked as received.
func SaveUniqueFile(dir, rawName string, src io.Reader, expectedSize int) (string, error) {
	if expectedSize < 1 || expectedSize > MaxFile {
		return "", errors.New("파일 크기는 1 B 이상 100 MiB 이하여야 합니다")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	partial := filepath.Join(dir, partialPrefix+secret()[:12]+partialSuffix)
	f, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return "", err
	}
	defer os.Remove(partial) // Already gone after a successful rename.
	_, err = io.CopyN(f, src, int64(expectedSize))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	markReceived(partial)

	safe := SanitizeFileName(rawName)
	ext := filepath.Ext(safe)
	stem := strings.TrimSuffix(safe, ext)
	for i := 0; i < 1000; i++ {
		name := safe
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		candidate := filepath.Join(dir, name)
		// Rename overwrites, so claim the name first. Hard links would not need this,
		// but exFAT and some network disks lack them.
		claim, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		claim.Close()
		if err := os.Rename(partial, candidate); err != nil {
			os.Remove(candidate)
			return "", err
		}
		return candidate, nil
	}
	return "", errors.New("동일한 이름의 파일이 너무 많습니다")
}

const (
	partialPrefix = ".clipbridge-"
	partialSuffix = ".part"
)

// cleanPartials removes downloads that a killed app left behind. Newer ones may
// still be in progress.
func cleanPartials(dir string) {
	found, _ := filepath.Glob(filepath.Join(dir, partialPrefix+"*"+partialSuffix))
	for _, path := range found {
		if st, err := os.Stat(path); err == nil && time.Since(st.ModTime()) > 2*fileTimeout {
			_ = os.Remove(path)
		}
	}
}

// The spool lives beside the identity so that a killed hub's leftovers are
// found and removed by the next startHub.
func spoolPath(identity string) string {
	return filepath.Join(filepath.Dir(identity), "spool")
}

// markReceived labels a saved file like a browser download, so that Gatekeeper and
// SmartScreen check it before it can run. Failure is harmless: not every disk
// supports the label.
func markReceived(path string) {
	switch runtime.GOOS {
	case "darwin":
		value := fmt.Sprintf("0081;%x;ClipBridge;", time.Now().Unix())
		_ = exec.Command("/usr/bin/xattr", "-w", "com.apple.quarantine", value, path).Run()
	case "windows":
		_ = os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0600)
	}
}

func (h *hub) ensureSpoolDir() (string, error) {
	if h.spoolDir != "" {
		return h.spoolDir, nil
	}
	dir := spoolPath(h.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	h.spoolDir = dir
	return dir, nil
}

// Called under h.mu.
func (h *hub) pruneFiles() {
	now := time.Now().UTC()
	kept := h.files[:0]
	total := 0
	// ponytail: evicts the oldest file past 1 GiB, even if a slow receiver still wants it.
	for _, f := range h.files {
		if !now.Before(f.expires) || len(kept) >= maxSpooledFiles || total+f.info.Size > maxSpooledBytes {
			_ = os.Remove(f.path)
			continue
		}
		total += f.info.Size
		kept = append(kept, f)
	}
	clear(h.files[len(kept):])
	h.files = kept
	h.forgetMissingFiles()
}

// forgetMissingFiles drops history entries and events that offer a file the hub no
// longer holds. Called under h.mu.
func (h *hub) forgetMissingFiles() {
	held := map[string]bool{}
	for _, f := range h.files {
		held[f.info.ID] = true
	}
	h.history = slices.DeleteFunc(h.history, func(e historyEntry) bool { return e.meta.Kind == "file" && !held[e.meta.ID] })
	h.events = slices.DeleteFunc(h.events, func(e busEvent) bool { return e.kind == "file" && !held[e.id] })
}

// Called under h.mu.
func (h *hub) clearFiles() {
	for _, f := range h.files {
		_ = os.Remove(f.path)
	}
	h.files = nil
}

func (h *hub) storeFileFromReader(sender, rawName, target string, size int, src io.Reader) (FileInfo, error) {
	if size < 1 || size > MaxFile {
		return FileInfo{}, errors.New("100 MiB 이하의 파일만 전송할 수 있습니다")
	}
	safeName := SanitizeFileName(rawName)
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return FileInfo{}, errors.New("허브가 중지되었습니다")
	}
	if sender != "local" && !h.id.Clients[sender] {
		h.mu.Unlock()
		return FileInfo{}, errors.New("기기 연결을 다시 설정하세요")
	}
	if !h.validTarget(target) {
		h.mu.Unlock()
		return FileInfo{}, errors.New("대상 기기를 다시 선택하세요")
	}
	dir, err := h.ensureSpoolDir()
	h.mu.Unlock()
	if err != nil {
		return FileInfo{}, errors.New("임시 저장소를 준비하지 못했습니다")
	}

	tmp, err := os.CreateTemp(dir, "upload-*")
	if err != nil {
		return FileInfo{}, errors.New("임시 파일을 만들지 못했습니다")
	}
	tmpPath := tmp.Name()
	written, copyErr := io.CopyN(tmp, src, int64(size))
	closeErr := tmp.Close()
	if copyErr != nil || written != int64(size) || closeErr != nil {
		_ = os.Remove(tmpPath)
		return FileInfo{}, errors.New("파일 전송이 중단되었습니다")
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || (sender != "local" && !h.id.Clients[sender]) || !h.validTarget(target) {
		_ = os.Remove(tmpPath)
		return FileInfo{}, errors.New("허브 연결이 종료되었습니다")
	}
	h.pruneFiles()
	exp := time.Now().UTC().Add(fileLifetime)
	info := FileInfo{Name: safeName, Size: size}
	rev := h.pushEvent(busEvent{
		author:  sender,
		target:  target,
		kind:    "file",
		file:    &info,
		expires: exp,
	})
	info.ID = rev
	h.events[len(h.events)-1].file = &FileInfo{ID: rev, Name: safeName, Size: size}
	h.files = append([]spooledFile{{
		info:    info,
		path:    tmpPath,
		author:  sender,
		target:  target,
		expires: exp,
	}}, h.files...)
	h.pruneFiles()
	h.recordFileHistory(sender, info)
	time.AfterFunc(fileLifetime+time.Second, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.pruneFiles()
	})
	return info, nil
}

func (h *hub) uploadFile(c net.Conn, r Request) Reply {
	sender := digest([]byte(r.Token))
	h.mu.Lock()
	valid := !h.closed && h.id.Clients[sender] && h.validTarget(r.Target)
	if valid {
		if name := cleanDeviceName(r.Device); name != "" && h.id.Names[sender] != name {
			h.id.Names[sender] = name
			_ = save(h.path, h.id)
		}
	}
	h.mu.Unlock()
	if !valid || r.Size < 1 || r.Size > MaxFile || strings.TrimSpace(r.Name) == "" {
		return Reply{Error: "100 MiB 이하의 파일과 기기 인증을 확인하세요"}
	}
	select {
	case h.uploads <- struct{}{}:
		defer func() { <-h.uploads }()
	default:
		return Reply{Error: "다른 파일 또는 이미지 전송 중입니다. 잠시 후 다시 시도하세요"}
	}
	c.SetDeadline(time.Now().Add(fileTimeout))
	if err := writePacket(c, Reply{Ready: true}); err != nil {
		return Reply{Error: "전송 준비 실패"}
	}
	info, err := h.storeFileFromReader(sender, r.Name, r.Target, r.Size, c)
	if err != nil {
		return Reply{Error: err.Error()}
	}
	return Reply{ID: info.ID, File: &info}
}

func (h *hub) lookupFile(sender, itemID string) (spooledFile, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return spooledFile{}, errors.New("허브가 중지되었습니다")
	}
	if sender != "local" && !h.id.Clients[sender] {
		return spooledFile{}, errors.New("기기 연결을 다시 설정하세요")
	}
	h.pruneFiles()
	if len(h.files) == 0 {
		return spooledFile{}, errors.New("최근 10분 이내에 전송된 파일이 없습니다")
	}
	if itemID == "" {
		return h.files[0], nil
	}
	for _, f := range h.files {
		if f.info.ID == itemID {
			return f, nil
		}
	}
	return spooledFile{}, errors.New("파일 보관 시간(10분)이 만료되었거나 삭제되었습니다")
}

func (h *hub) serveFile(c net.Conn, r Request) {
	refuse := func(message string) {
		if r.Lang == "en" {
			message = translate(message)
		}
		_ = writePacket(c, Reply{Error: message})
	}
	sender := digest([]byte(r.Token))
	sf, err := h.lookupFile(sender, r.ItemID)
	if err != nil {
		refuse(err.Error())
		return
	}
	f, err := os.Open(sf.path)
	if err != nil {
		refuse("임시 파일을 읽을 수 없습니다")
		return
	}
	defer f.Close()
	c.SetDeadline(time.Now().Add(fileTimeout))
	out := Reply{ID: sf.info.ID, Size: sf.info.Size, File: &sf.info}
	if writePacket(c, out) == nil {
		_, _ = io.CopyN(c, f, int64(sf.info.Size))
	}
}

func openForSending(path string) (*os.File, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, errors.New("전송할 파일을 읽을 수 없습니다")
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, 0, errors.New("폴더가 아닌 일반 파일만 보낼 수 있습니다")
	}
	if st.Size() < 1 || st.Size() > MaxFile {
		f.Close()
		return nil, 0, errors.New("1 B 이상 100 MiB 이하의 파일만 보낼 수 있습니다")
	}
	return f, int(st.Size()), nil
}

func (h *hub) storeLocalFile(m *moving, path, target string) (FileInfo, error) {
	f, size, err := openForSending(path)
	if err != nil {
		return FileInfo{}, err
	}
	defer f.Close()
	return h.storeFileFromReader("local", filepath.Base(path), target, size, m.count(f, filepath.Base(path), size))
}

func uploadFileClient(m *moving, cred Credentials, localPath, target string) (FileInfo, error) {
	f, size, err := openForSending(localPath)
	if err != nil {
		return FileInfo{}, err
	}
	defer f.Close()
	addr, err := address(cred.Host)
	if err != nil {
		return FileInfo{}, err
	}
	conn, err := dialPinned(m.ctx, addr, cred.Pin)
	if err != nil {
		return FileInfo{}, err
	}
	defer conn.Close()
	defer closeOnCancel(m.ctx, conn)()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	req := Request{
		Op:     "putFile",
		Token:  cred.Token,
		Device: LocalDeviceName(),
		Name:   SanitizeFileName(filepath.Base(localPath)),
		Size:   size,
		Target: target,
	}
	if err := writePacket(conn, req); err != nil {
		return FileInfo{}, err
	}
	var ack Reply
	if err := readPacket(conn, &ack); err != nil {
		return FileInfo{}, err
	}
	if ack.Error != "" {
		return FileInfo{}, errors.New(ack.Error)
	}
	if !ack.Ready {
		return FileInfo{}, errFormat
	}
	conn.SetDeadline(time.Now().Add(fileTimeout))
	if _, err := io.CopyN(conn, m.count(f, filepath.Base(localPath), size), int64(size)); err != nil {
		return FileInfo{}, err
	}
	var res Reply
	if err := readPacket(conn, &res); err != nil {
		return FileInfo{}, err
	}
	if res.Error != "" {
		return FileInfo{}, errors.New(res.Error)
	}
	if res.File == nil {
		return FileInfo{}, errFormat
	}
	return *res.File, nil
}

func downloadFileToDir(m *moving, h *hub, cred Credentials, itemID, destDir string) (string, FileInfo, error) {
	if h != nil {
		sf, err := h.lookupFile("local", itemID)
		if err != nil {
			return "", FileInfo{}, err
		}
		f, err := os.Open(sf.path)
		if err != nil {
			return "", FileInfo{}, errors.New("임시 파일을 열 수 없습니다")
		}
		defer f.Close()
		saved, err := SaveUniqueFile(destDir, sf.info.Name, m.count(f, sf.info.Name, sf.info.Size), sf.info.Size)
		return saved, sf.info, err
	}
	addr, err := address(cred.Host)
	if err != nil {
		return "", FileInfo{}, err
	}
	conn, err := dialPinned(m.ctx, addr, cred.Pin)
	if err != nil {
		return "", FileInfo{}, err
	}
	defer conn.Close()
	defer closeOnCancel(m.ctx, conn)()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	req := Request{
		Op:     "getFile",
		Token:  cred.Token,
		Device: LocalDeviceName(),
		ItemID: itemID,
	}
	if err := writePacket(conn, req); err != nil {
		return "", FileInfo{}, err
	}
	var res Reply
	if err := readPacket(conn, &res); err != nil {
		return "", FileInfo{}, err
	}
	if res.Error != "" {
		return "", FileInfo{}, errors.New(res.Error)
	}
	if res.File == nil || res.Size < 1 || res.Size > MaxFile || res.Size != res.File.Size {
		return "", FileInfo{}, errFormat
	}
	conn.SetDeadline(time.Now().Add(fileTimeout))
	saved, err := SaveUniqueFile(destDir, res.File.Name, m.count(conn, res.File.Name, res.Size), res.Size)
	return saved, *res.File, err
}

func dialPinned(ctx context.Context, addr, pin string) (net.Conn, error) {
	if len(pin) != 52 {
		return nil, errPin
	}
	return dial(ctx, addr, pin, nil)
}
