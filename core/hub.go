package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type identity struct {
	Certificate []byte
	Private     []byte
	Clients     map[string]bool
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
		if err = save(path, id); err != nil {
			return id, nil, err
		}
	} else if err != nil {
		return id, nil, err
	}
	key, err := x509.ParseECPrivateKey(id.Private)
	if err != nil || id.Clients == nil || len(id.Certificate) == 0 {
		return id, nil, errFormat
	}
	return id, &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{id.Certificate}, PrivateKey: key}}}, nil
}

type hub struct {
	mu                     sync.Mutex
	id                     identity
	path                   string
	listener               net.Listener
	closed                 bool
	changed                chan struct{}
	uploads                chan struct{}
	image                  []byte
	code                   string
	until, itemUntil       time.Time
	remaining              int
	revision, author, text string
	expires                *time.Timer
	onPair                 func(int)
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
	h := &hub{uploads: make(chan struct{}, 2), id: id, path: path, listener: ln, changed: make(chan struct{}), revision: secret(), onPair: onPair}
	go h.serve()
	return h, nil
}
func (h *hub) serve() {
	slots := make(chan struct{}, 32)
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
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		go func() {
			defer func() { c.Close(); <-slots }()
			c.SetDeadline(time.Now().Add(5 * time.Second))
			var req Request
			if readPacket(c, &req) != nil {
				return
			}
			c.SetDeadline(time.Now().Add(watchTime + 5*time.Second))
			var out Reply
			if req.Op == "putImage" {
				out = h.upload(c, req)
			} else {
				out = h.handle(req, false)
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
	h.id.Clients = map[string]bool{}
	h.clear()
	return save(h.path, h.id)
}

// Called under h.mu. Replacing the channel wakes all waiting desktops.
func (h *hub) clear() {
	if h.expires != nil {
		h.expires.Stop()
	}
	h.image = nil
	h.text, h.author, h.revision = "", "", secret()
	close(h.changed)
	h.changed = make(chan struct{})
}
func (h *hub) enroll(code string) Reply {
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
	if err := save(h.path, h.id); err != nil {
		delete(h.id.Clients, k)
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
		return h.enroll(r.Code)
	}
	sender := digest([]byte(r.Token))
	if local {
		sender = "local"
	} else if !h.id.Clients[sender] {
		return Reply{Error: "기기 연결을 다시 설정하세요"}
	}
	switch r.Op {
	case "put", "putImage":
		if r.Op == "putImage" && (len(r.Image) == 0 || r.Size != len(r.Image) || r.Text != "") {
			return Reply{Error: "이미지 크기를 확인하세요"}
		}
		if r.Op == "put" && !validText(r.Text) {
			return Reply{Error: "64 KiB 이하의 텍스트만 보낼 수 있습니다"}
		}
		h.clear()
		h.author, h.text, h.image = sender, r.Text, r.Image
		h.itemUntil = time.Now().UTC().Add(lifetime)
		rev := h.revision
		h.expires = time.AfterFunc(lifetime, func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.revision == rev {
				h.clear()
			}
		})
		return Reply{ID: rev}
	case "get":
		h.expireIfNeeded()
		if h.text == "" && len(h.image) == 0 {
			return Reply{Error: "최근 2분 이내에 공유한 항목이 없습니다"}
		}
		if !r.Images && len(h.image) > 0 {
			return Reply{Error: "최근 이미지는 컴퓨터에서 받을 수 있습니다"}
		}
		return h.payload(r.Images)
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
		out := Reply{ID: h.revision}
		if r.After != h.revision && sender != h.author {
			out = h.payload(r.Images)
		}
		return out
	default:
		return Reply{Error: errFormat.Error()}
	}
}

func perform(h *hub, cred Credentials, r Request) (Reply, error) {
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
	out, _, err := exchange(addr, cred.Pin, r)
	return out, err
}
