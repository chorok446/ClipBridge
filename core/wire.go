package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	Port                 = "48321"
	MaxText              = 64 * 1024
	maxPacket            = 512 * 1024
	lifetime             = 2 * time.Minute
	historyLifetime      = 24 * time.Hour
	maxHistoryItems      = 20
	maxHistoryImageBytes = 64 << 20
	maxEvents            = 64 // Clipboard and link events; files have their own limit.
	watchTime            = 18 * time.Second
)

type DeviceInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Seen int64  `json:"seen,omitempty"` // Last contact since the hub started. Only shown on the hub.
}

type FileInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int    `json:"size"`
}

type HistoryItem struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Preview string `json:"preview"`
	URL     string `json:"url,omitempty"`
	From    string `json:"from,omitempty"`
	Size    int    `json:"size,omitempty"`
	At      int64  `json:"at"`
}

var (
	errFormat = errors.New("잘못된 요청입니다")
	errPin    = errors.New("허브 인증서가 다릅니다. 주소와 연결 코드를 확인하세요")
	base      = base32.StdEncoding.WithPadding(base32.NoPadding)
)

type Request struct {
	Images bool   `json:"images,omitempty"`
	Size   int    `json:"size,omitempty"`
	Image  []byte `json:"-"`
	Op     string `json:"op"`
	Token  string `json:"token,omitempty"`
	Code   string `json:"code,omitempty"`
	Text   string `json:"text,omitempty"`
	After  string `json:"after,omitempty"`
	ItemID string `json:"itemId,omitempty"`
	Target string `json:"target,omitempty"`
	Device string `json:"device,omitempty"`
	Name   string `json:"name,omitempty"`
	Lang   string `json:"lang,omitempty"` // "en" translates errors and previews in the reply
}

type Reply struct {
	Ready   bool          `json:"ready,omitempty"`
	Size    int           `json:"size,omitempty"`
	Image   []byte        `json:"-"`
	Error   string        `json:"error,omitempty"`
	ID      string        `json:"id,omitempty"`
	Token   string        `json:"token,omitempty"`
	Text    string        `json:"text,omitempty"`
	OpenURL string        `json:"openUrl,omitempty"`
	File    *FileInfo     `json:"file,omitempty"`
	From    string        `json:"from,omitempty"`
	History []HistoryItem `json:"history,omitempty"`
	Devices []DeviceInfo  `json:"devices,omitempty"`
}

type Credentials struct {
	Host  string
	Pin   string
	Token string
}

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return base.EncodeToString(h[:])
}

func address(host string) (string, error) {
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || (!ip.IsPrivate() && !ip.IsLoopback()) {
		return "", errors.New("허브의 사설 IPv4 주소를 입력하세요")
	}
	return net.JoinHostPort(ip.String(), Port), nil
}

func validText(s string) bool {
	return len(s) > 0 && len(s) <= MaxText && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func readPacket(r io.Reader, obj any) error {
	var n uint32
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return err
	}
	if n < 2 || n > maxPacket {
		return errFormat
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	if !utf8.Valid(data) {
		return errFormat
	}
	return json.Unmarshal(data, obj)
}

func writePacket(w io.Writer, obj any) error {
	b, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	if len(b) > maxPacket {
		return errFormat
	}
	if err = binary.Write(w, binary.BigEndian, uint32(len(b))); err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func verifyPin(pin string, fullOut *string) func(tls.ConnectionState) error {
	return func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) != 1 {
			return errPin
		}
		full := digest(cs.PeerCertificates[0].Raw)
		if fullOut != nil {
			*fullOut = full
		}
		if subtle.ConstantTimeCompare([]byte(full[:len(pin)]), []byte(pin)) != 1 {
			return errPin
		}
		return nil
	}
}

// Each TLS connection carries exactly one request and response. Only the
// certificate pin from the out-of-band pairing screen is trusted, never a CA.
func exchange(addr, pin string, req Request) (Reply, string, error) {
	return exchangeContext(context.Background(), addr, pin, req)
}

// dial connects to the hub whose certificate starts with pin. Cancelling ctx later
// does not affect the connection; use closeOnCancel for that.
func dial(ctx context.Context, addr, pin string, full *string) (net.Conn, error) {
	d := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 4 * time.Second},
		Config:    &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, VerifyConnection: verifyPin(pin, full)},
	}
	return d.DialContext(ctx, "tcp4", addr)
}

// closeOnCancel interrupts reads and writes on conn when ctx is cancelled.
func closeOnCancel(ctx context.Context, conn net.Conn) (stop func() bool) {
	return context.AfterFunc(ctx, func() { conn.Close() })
}

func exchangeContext(ctx context.Context, addr, pin string, req Request) (Reply, string, error) {
	var res Reply
	var full string
	if (req.Op == "pair" && len(pin) != 16) || (req.Op != "pair" && len(pin) != 52) {
		return res, "", errPin
	}
	conn, err := dial(ctx, addr, pin, &full)
	if err != nil {
		return res, "", err
	}
	defer conn.Close()
	defer closeOnCancel(ctx, conn)()
	deadline := 5 * time.Second
	if req.Op == "watch" {
		deadline += watchTime
	}
	conn.SetDeadline(time.Now().Add(deadline))
	if err := writePacket(conn, req); err != nil {
		return res, "", err
	}
	if req.Op == "putImage" {
		var ack Reply
		if err := readPacket(conn, &ack); err != nil {
			return res, "", err
		}
		if !ack.Ready || ack.Error != "" {
			return res, "", errFormat
		}
		conn.SetDeadline(time.Now().Add(imageTimeout))
		if _, err := conn.Write(req.Image); err != nil {
			return res, "", err
		}
	}
	if err := readPacket(conn, &res); err != nil {
		return res, "", err
	}
	if res.Error != "" {
		return res, "", errors.New(res.Error)
	}
	if res.Size != 0 {
		if !req.Images || res.Size < 1 || res.Size > MaxImage || res.Text != "" {
			return Reply{}, "", errFormat
		}
		conn.SetDeadline(time.Now().Add(imageTimeout))
		res.Image = make([]byte, res.Size)
		if _, err := io.ReadFull(conn, res.Image); err != nil {
			return Reply{}, "", err
		}
	}
	return res, full, nil
}

func pair(ctx context.Context, host, code string) (Credentials, error) {
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
	if len(code) != 22 {
		return Credentials{}, errors.New("연결 코드 22자를 모두 입력하세요")
	}
	addr, err := address(host)
	if err != nil {
		return Credentials{}, err
	}
	r, pin, err := exchangeContext(ctx, addr, code[:16], Request{Op: "pair", Code: code[16:], Device: LocalDeviceName()})
	if err != nil {
		return Credentials{}, err
	}
	if len(r.Token) != 52 {
		return Credentials{}, errFormat
	}
	return Credentials{host, pin, r.Token}, nil
}

func secret() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base.EncodeToString(b)
}
