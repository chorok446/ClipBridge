package core

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type identity struct {
	Certificate []byte
	Private     []byte
	Clients     map[string]bool
	Names       map[string]string `json:"Names,omitempty"`
}

// All persistent state contains only authentication material and settings.
func load(path string, value any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, value)
}
func save(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func loadIdentity(path string) (identity, *tls.Config, error) {
	var id identity
	err := load(path, &id)
	if os.IsNotExist(err) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return id, nil, err
		}
		cert := &x509.Certificate{Subject: pkix.Name{CommonName: "ClipBridge"}, SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour),
			NotAfter: time.Now().AddDate(10, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		id.Certificate, err = x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
		if err != nil {
			return id, nil, err
		}
		id.Private, err = x509.MarshalECPrivateKey(key)
		if err != nil {
			return id, nil, err
		}
		id.Clients = map[string]bool{}
		id.Names = map[string]string{}
		if err = save(path, id); err != nil {
			return id, nil, err
		}
	} else if err != nil {
		return id, nil, err
	}
	if id.Names == nil {
		id.Names = map[string]string{}
	}
	key, err := x509.ParseECPrivateKey(id.Private)
	if err != nil || id.Clients == nil || len(id.Certificate) == 0 {
		return id, nil, errFormat
	}
	return id, &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{id.Certificate}, PrivateKey: key}}}, nil
}

var errUnknownDevice = errors.New("이미 해제된 기기입니다")

type historyEntry struct {
	meta    HistoryItem
	author  string
	text    string
	image   []byte
	expires time.Time
}

type busEvent struct {
	seq     uint64
	id      string
	author  string
	target  string
	kind    string // "clip", "link", "file"
	text    string
	image   []byte
	openURL string
	file    *FileInfo
	expires time.Time
}

type hub struct {
	mu                     sync.Mutex
	id                     identity
	path                   string
	spoolDir               string
	listener               net.Listener
	closed                 bool
	changed                chan struct{}
	uploads                chan struct{}
	image                  []byte
	history                []historyEntry
	events                 []busEvent
	files                  []spooledFile
	code                   string
	until, itemUntil       time.Time
	remaining              int
	revision, author, text string
	epoch                  string // Random per run. Prefixes every revision.
	seq                    uint64 // Counts revisions; see wake.
	expires                *time.Timer
	onPair                 func(int)
	transfers              map[net.Conn]string // Clients by file or image connection.
	lastSeen               map[string]time.Time
	former                 map[string]string // Names of removed devices, for their history items.
}

func startHub(path, bind string, onPair func(int)) (*hub, error) {
	id, config, err := loadIdentity(path)
	if err != nil {
		return nil, err
	}
	ln, err := tls.Listen("tcp4", bind, config)
	if err != nil {
		return nil, err
	}
	_ = os.RemoveAll(spoolPath(path))
	h := &hub{uploads: make(chan struct{}, 2), id: id, path: path, listener: ln, changed: make(chan struct{}), epoch: secret()[:39], onPair: onPair,
		transfers: map[net.Conn]string{}, lastSeen: map[string]time.Time{}, former: map[string]string{}}
	h.wake()
	go h.serve()
	return h, nil
}
func (h *hub) serve() {
	slots := make(chan struct{}, 32)
	perIP := map[string]int{} // One address must not hold every slot.
	var mu sync.Mutex
	for {
		c, err := h.listener.Accept()
		if err != nil {
			return
		}
		ip := c.RemoteAddr().(*net.TCPAddr).IP
		if !ip.IsPrivate() && !ip.IsLoopback() {
			c.Close()
			continue
		}
		from := ip.String()
		mu.Lock()
		busy := perIP[from] >= 16
		mu.Unlock()
		if busy {
			c.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		mu.Lock()
		perIP[from]++
		mu.Unlock()
		go func() {
			defer func() {
				c.Close()
				mu.Lock()
				if perIP[from]--; perIP[from] == 0 {
					delete(perIP, from)
				}
				mu.Unlock()
				<-slots
			}()
			c.SetDeadline(time.Now().Add(5 * time.Second))
			var req Request
			if readPacket(c, &req) != nil {
				return
			}
			c.SetDeadline(time.Now().Add(watchTime + 5*time.Second))
			switch req.Op {
			case "getFile", "putFile", "putImage":
				defer h.track(c, digest([]byte(req.Token)))()
			}
			if req.Op == "getFile" {
				h.serveFile(c, req)
				return
			}
			var out Reply
			switch req.Op {
			case "putImage":
				out = h.upload(c, req)
			case "putFile":
				out = h.uploadFile(c, req)
			default:
				out = h.handle(req, false)
			}
			if req.Lang == "en" {
				out.Error = translate(out.Error)
				translateHistory(out.History)
			}
			if len(out.Image) > 0 {
				c.SetDeadline(time.Now().Add(imageTimeout))
			}
			if writePacket(c, out) == nil && len(out.Image) > 0 {
				c.Write(out.Image)
			}
		}()
	}
}
func (h *hub) stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.closed = true
		h.listener.Close()
		h.history = nil
		h.events = nil
		h.clearFiles()
		if h.spoolDir != "" {
			_ = os.RemoveAll(h.spoolDir)
			h.spoolDir = ""
		}
		h.clear()
	}
}
func (h *hub) invite() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return ""
	}
	h.code = fmt.Sprintf("%06d", n)
	h.until = time.Now().UTC().Add(lifetime)
	h.remaining = 5
	p := digest(h.id.Certificate)
	return p[:4] + "-" + p[4:8] + "-" + p[8:12] + "-" + p[12:16] + "-" + h.code
}

func (h *hub) revoke() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.code = ""
	for client := range h.id.Clients {
		h.drop(client)
	}
	h.id.Clients = map[string]bool{}
	h.id.Names = map[string]string{}
	h.history = nil
	h.events = nil
	h.clearFiles()
	h.clear()
	return save(h.path, h.id)
}

// track registers a transfer so that removing its device can interrupt it. Register
// before checking the token: a removal in between then either closes or refuses it.
func (h *hub) track(c net.Conn, client string) (done func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.transfers[c] = client
	if h.id.Clients[client] {
		h.lastSeen[client] = time.Now()
	}
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.transfers, c)
	}
}

// drop ends the access of one client. Called under h.mu.
func (h *hub) drop(client string) {
	h.former[client] = h.nameOf(client)
	delete(h.id.Clients, client)
	delete(h.id.Names, client)
	delete(h.lastSeen, client)
	for c, owner := range h.transfers {
		if owner == client {
			c.Close()
		}
	}
}

// remove ends the access of one device and leaves the others, and what they share, alone.
func (h *hub) remove(id string) (name string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for client := range h.id.Clients {
		if publicDeviceID(client) == id {
			h.drop(client)
			h.wake() // Its waiting request ends now, and the others learn about it.
			return h.former[client], save(h.path, h.id)
		}
	}
	return "", errUnknownDevice
}

// wake starts a new revision. Revisions are opaque to clients but ordered for the hub,
// so a client that was away for long still gets exactly what it has not seen.
func (h *hub) wake() string {
	h.seq++
	h.revision = h.epoch + base.EncodeToString(binary.BigEndian.AppendUint64(nil, h.seq))
	close(h.changed)
	h.changed = make(chan struct{})
	return h.revision
}

func (h *hub) pushEvent(ev busEvent) string {
	ev.id = h.wake()
	ev.seq = h.seq
	h.events = append(h.events, ev)
	h.pruneEvents()
	return ev.id
}

// pruneEvents bounds the events kept for clients that are away. File events live as
// long as their file, see forgetMissingFiles, so that many copies can't push them out.
func (h *hub) pruneEvents() {
	now := time.Now().UTC()
	h.events = slices.DeleteFunc(h.events, func(ev busEvent) bool { return !now.Before(ev.expires) })
	others, images := 0, 0
	for i := len(h.events) - 1; i >= 0; i-- {
		ev := &h.events[i]
		if ev.kind != "file" {
			others++
		}
		if images += len(ev.image); images > maxHistoryImageBytes {
			ev.image = nil
		}
		if others > maxEvents && ev.kind != "file" {
			ev.expires = time.Time{}
		}
	}
	h.events = slices.DeleteFunc(h.events, func(ev busEvent) bool { return ev.expires.IsZero() })
}

// seen returns how far a client got. A revision from before the hub restarted
// predates every event.
func (h *hub) seen(revision string) uint64 {
	tail, ok := strings.CutPrefix(revision, h.epoch)
	if !ok {
		return 0
	}
	b, err := base.DecodeString(tail)
	if err != nil || len(b) != 8 {
		return 0
	}
	return binary.BigEndian.Uint64(b)
}

// Called under h.mu. Replacing the channel wakes all waiting desktops.
func (h *hub) clear() {
	if h.expires != nil {
		h.expires.Stop()
	}
	h.image = nil
	h.text, h.author = "", ""
	h.wake()
}

func cleanDeviceName(s string) string {
	clean := strings.Join(strings.Fields(s), " ")
	runes := []rune(clean)
	if len(runes) > 36 {
		clean = string(runes[:36])
	}
	return clean
}

func LocalDeviceName() string {
	host, _ := os.Hostname()
	host = strings.TrimSuffix(strings.TrimSpace(host), ".local")
	prefix := T("데스크톱")
	if runtime.GOOS == "darwin" {
		prefix = "Mac"
	} else if runtime.GOOS == "windows" {
		prefix = "Windows"
	}
	if host == "" {
		return prefix
	}
	return cleanDeviceName(prefix + " · " + host)
}

func publicDeviceID(sender string) string {
	if sender == "local" {
		return "hub"
	}
	if len(sender) >= 10 {
		return sender[:10]
	}
	return sender
}

// Called under h.mu.
func (h *hub) nameOf(author string) string {
	if author == "local" {
		return LocalDeviceName()
	}
	if name := h.id.Names[author]; name != "" {
		return name
	}
	if name := h.former[author]; name != "" {
		return name
	}
	return T("기기 ") + publicDeviceID(author)[:4]
}

func (h *hub) devicesFor(caller string) []DeviceInfo {
	var out []DeviceInfo
	if caller != "local" {
		out = append(out, DeviceInfo{ID: "hub", Name: h.nameOf("local")})
	}
	for client := range h.id.Clients {
		if client == caller {
			continue
		}
		id := publicDeviceID(client)
		info := DeviceInfo{ID: id, Name: h.nameOf(client)}
		if at, ok := h.lastSeen[client]; ok && caller == "local" {
			info.Seen = at.Unix()
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (h *hub) validTarget(target string) bool {
	if target == "" || target == "hub" {
		return true
	}
	for client := range h.id.Clients {
		if publicDeviceID(client) == target {
			return true
		}
	}
	return false
}

func (h *hub) enroll(code, device string) Reply {
	if h.code == "" || h.remaining <= 0 || !time.Now().Before(h.until) {
		return Reply{Error: "허브에서 새 연결 코드를 발급하세요"}
	}
	h.remaining--
	if subtle.ConstantTimeCompare([]byte(h.code), []byte(code)) != 1 {
		return Reply{Error: "연결 코드가 일치하지 않습니다"}
	}
	h.code = ""
	token := secret()
	k := digest([]byte(token))
	h.id.Clients[k] = true
	if name := cleanDeviceName(device); name != "" {
		h.id.Names[k] = name
	}
	if err := save(h.path, h.id); err != nil {
		delete(h.id.Clients, k)
		delete(h.id.Names, k)
		return Reply{Error: "허브에 기기를 저장하지 못했습니다"}
	}
	if h.onPair != nil {
		go h.onPair(len(h.id.Clients))
	}
	return Reply{Token: token}
}
func (h *hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.id.Clients)
}
func isHTTPURL(s string) bool {
	s = strings.TrimSpace(s)
	// Quotes and backslashes never belong in a URL and could split the command line
	// of the browser that opens it.
	if s == "" || strings.ContainsAny(s, "\"<>\\`") || strings.IndexFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0 {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func ExtractHTTPURL(s string) string {
	for _, token := range strings.Fields(s) {
		candidate := strings.TrimRight(token, ".,;)'>\"]")
		candidate = strings.TrimLeft(candidate, "(<'\"[")
		if isHTTPURL(candidate) && len(candidate) <= 4096 {
			return candidate
		}
	}
	return ""
}

func summarizeText(s string) (string, string) {
	kind := "text"
	if isHTTPURL(s) {
		kind = "link"
	}
	clean := strings.Join(strings.Fields(s), " ")
	runes := []rune(clean)
	if len(runes) > 80 {
		clean = string(runes[:80]) + "…"
	}
	if clean == "" {
		clean = "(공백 텍스트)"
	}
	return kind, clean
}

func summarizeImage(data []byte) string {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	kb := max(1, (len(data)+1023)/1024)
	if err != nil {
		return fmt.Sprintf("이미지 (%d KB)", kb)
	}
	return fmt.Sprintf("%s 이미지 · %d×%d (%d KB)", strings.ToUpper(format), cfg.Width, cfg.Height, kb)
}

func (h *hub) pruneHistory() {
	now := time.Now().UTC()
	kept := h.history[:0]
	totalImages := 0
	for _, entry := range h.history {
		if !now.Before(entry.expires) {
			continue
		}
		if len(kept) >= maxHistoryItems {
			break
		}
		if len(entry.image) > 0 && totalImages+len(entry.image) > maxHistoryImageBytes && len(kept) > 0 {
			continue
		}
		totalImages += len(entry.image)
		kept = append(kept, entry)
	}
	clear(h.history[len(kept):]) // Release the images.
	h.history = kept
}

func (h *hub) recordHistory(author, rev, text string, img []byte) {
	h.pruneHistory()
	now := time.Now().UTC()
	meta := HistoryItem{ID: rev, At: now.Unix()}
	if len(img) > 0 {
		meta.Kind = "image"
		meta.Preview = summarizeImage(img)
		meta.Size = len(img)
	} else {
		meta.Kind, meta.Preview = summarizeText(text)
		meta.URL = ExtractHTTPURL(text)
		meta.Size = len(text)
	}
	entry := historyEntry{meta: meta, author: author, text: text, image: img, expires: now.Add(historyLifetime)}
	if text != "" && len(h.history) > 0 && h.history[0].text == text {
		h.history[0] = entry
		return
	}
	h.history = append([]historyEntry{entry}, h.history...)
	h.pruneHistory()
}

func (h *hub) recordFileHistory(author string, info FileInfo) {
	h.pruneHistory()
	now := time.Now().UTC()
	meta := HistoryItem{
		ID:      info.ID,
		Kind:    "file",
		Preview: fmt.Sprintf("%s (%s)", info.Name, humanBytes(info.Size)),
		Size:    info.Size,
		At:      now.Unix(),
	}
	entry := historyEntry{meta: meta, author: author, expires: now.Add(fileLifetime)}
	h.history = append([]historyEntry{entry}, h.history...)
	h.pruneHistory()
}

func (h *hub) expireIfNeeded() {
	if (h.text != "" || len(h.image) > 0) && !time.Now().Before(h.itemUntil) {
		h.clear()
	}
}
func (h *hub) handle(r Request, local bool) Reply {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return Reply{Error: "허브가 중지되었습니다"}
	}
	if r.Op == "pair" {
		return h.enroll(r.Code, r.Device)
	}
	sender := digest([]byte(r.Token))
	if local {
		sender = "local"
	} else if !h.id.Clients[sender] {
		return Reply{Error: "기기 연결을 다시 설정하세요"}
	} else if name := cleanDeviceName(r.Device); name != "" && h.id.Names[sender] != name {
		h.id.Names[sender] = name
		_ = save(h.path, h.id)
	}
	if !local {
		h.lastSeen[sender] = time.Now()
	}
	switch r.Op {
	case "devices":
		return Reply{Devices: h.devicesFor(sender)}
	case "openLink":
		u := ExtractHTTPURL(r.Text)
		if u == "" {
			return Reply{Error: "http:// 또는 https:// 링크만 원격으로 열 수 있습니다"}
		}
		if !h.validTarget(r.Target) {
			return Reply{Error: "대상 기기를 다시 선택하세요"}
		}
		exp := time.Now().UTC().Add(lifetime)
		rev := h.pushEvent(busEvent{
			author:  sender,
			target:  r.Target,
			kind:    "link",
			openURL: u,
			expires: exp,
		})
		h.recordHistory(sender, rev, u, nil)
		return Reply{ID: rev, OpenURL: u}
	case "put", "putImage":
		if r.Op == "putImage" {
			if len(r.Image) == 0 || r.Size != len(r.Image) || r.Text != "" {
				return Reply{Error: "이미지 크기를 확인하세요"}
			}
			if local {
				if _, _, err := DecodeImage(r.Image); err != nil {
					return Reply{Error: "손상되었거나 너무 큰 이미지입니다"}
				}
			}
		}
		if r.Op == "put" && !validText(r.Text) {
			return Reply{Error: "64 KiB 이하의 텍스트만 보낼 수 있습니다"}
		}
		if h.expires != nil {
			h.expires.Stop()
		}
		exp := time.Now().UTC().Add(lifetime)
		h.author, h.text, h.image = sender, r.Text, r.Image
		h.itemUntil = exp
		rev := h.pushEvent(busEvent{
			author:  sender,
			kind:    "clip",
			text:    r.Text,
			image:   r.Image,
			expires: exp,
		})
		h.recordHistory(sender, rev, r.Text, r.Image)
		h.expires = time.AfterFunc(lifetime, func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.expireIfNeeded()
			h.pruneEvents()
		})
		return Reply{ID: rev}
	case "get":
		if r.ItemID != "" {
			h.pruneHistory()
			for _, entry := range h.history {
				if entry.meta.ID == r.ItemID {
					if entry.meta.Kind == "file" {
						return Reply{Error: "파일 받기를 지원하는 최신 버전으로 업데이트하세요"}
					}
					if !r.Images && len(entry.image) > 0 {
						return Reply{Error: "이미지 수신을 지원하지 않는 요청입니다"}
					}
					out := Reply{ID: entry.meta.ID, Text: entry.text}
					if r.Images && len(entry.image) > 0 {
						out.Image = entry.image
						out.Size = len(entry.image)
					}
					return out
				}
			}
			return Reply{Error: "해당 기록 항목이 만료되었거나 삭제되었습니다"}
		}
		h.expireIfNeeded()
		if h.text == "" && len(h.image) == 0 {
			return Reply{Error: "최근 2분 이내에 공유한 항목이 없습니다"}
		}
		if !r.Images && len(h.image) > 0 {
			return Reply{Error: "최근 이미지는 컴퓨터에서 받을 수 있습니다"}
		}
		return h.payload(r.Images)
	case "history":
		h.pruneHistory()
		list := make([]HistoryItem, len(h.history))
		for i, entry := range h.history {
			list[i] = entry.meta
			if entry.author != sender {
				list[i].From = h.nameOf(entry.author)
			}
		}
		return Reply{History: list, Devices: h.devicesFor(sender)}
	case "clearHistory":
		h.history = nil
		h.events = nil
		h.clearFiles()
		h.clear()
		return Reply{ID: h.revision}
	case "watch":
		if r.After == "" {
			return Reply{ID: h.revision}
		}
		if r.After == h.revision {
			ch := h.changed
			h.mu.Unlock()
			select {
			case <-ch:
			case <-time.After(watchTime):
			}
			h.mu.Lock()
		}
		if h.closed || (!local && !h.id.Clients[sender]) {
			return Reply{Error: "연결이 해제되었습니다"}
		}
		h.expireIfNeeded()
		if r.After == h.revision {
			return Reply{ID: h.revision}
		}
		now := time.Now().UTC()
		selfID := publicDeviceID(sender)
		seen := h.seen(r.After)
		for _, ev := range h.events {
			if ev.seq <= seen || !now.Before(ev.expires) || ev.author == sender {
				continue
			}
			if ev.target != "" && ev.target != selfID {
				continue
			}
			switch ev.kind {
			case "link":
				return Reply{ID: ev.id, OpenURL: ev.openURL, From: h.nameOf(ev.author)}
			case "file":
				return Reply{ID: ev.id, File: ev.file, From: h.nameOf(ev.author)}
			case "clip":
				if len(ev.image) > 0 || ev.text != "" {
					out := Reply{ID: ev.id, Text: ev.text, From: h.nameOf(ev.author)}
					if r.Images && len(ev.image) > 0 {
						out.Image = ev.image
						out.Size = len(ev.image)
					}
					return out
				}
			}
		}
		return Reply{ID: h.revision}
	default:
		return Reply{Error: errFormat.Error()}
	}
}

func perform(ctx context.Context, h *hub, cred Credentials, r Request) (Reply, error) {
	if h != nil {
		out := h.handle(r, true)
		if out.Error != "" {
			return out, errors.New(out.Error)
		}
		return out, nil
	}
	addr, err := address(cred.Host)
	if err != nil {
		return Reply{}, err
	}
	r.Token = cred.Token
	if r.Device == "" {
		r.Device = LocalDeviceName()
	}
	out, _, err := exchangeContext(ctx, addr, cred.Pin, r)
	return out, err
}
