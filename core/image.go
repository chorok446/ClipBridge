package core

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"time"
)

const (
	MaxImage     = 16 << 20
	MaxPixels    = 13_000_000
	imageTimeout = 35 * time.Second
)

// Bound allocation before decoding. Only still PNG and JPEG cross the wire.
func DecodeImage(body []byte) (image.Image, string, error) {
	if len(body) == 0 || len(body) > MaxImage {
		return nil, "", errFormat
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || (format != "png" && format != "jpeg") || cfg.Width < 1 || cfg.Height < 1 ||
		cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > MaxPixels {
		return nil, "", errFormat
	}
	return image.Decode(bytes.NewReader(body))
}

// Image bytes follow the small JSON control frame on the same authenticated TLS connection.
// Require an enrolled client before accepting a large body. Check again at commit time.
func (h *hub) upload(c net.Conn, r Request) Reply {
	h.mu.Lock()
	valid := !h.closed && h.id.Clients[digest([]byte(r.Token))]
	h.mu.Unlock()
	if !valid || r.Size < 1 || r.Size > MaxImage || r.Text != "" {
		return Reply{Error: "이미지 크기 또는 기기 인증을 확인하세요"}
	}
	select {
	case h.uploads <- struct{}{}:
		defer func() { <-h.uploads }()
	default:
		return Reply{Error: "이미지 처리 중입니다. 잠시 후 다시 시도하세요"}
	}
	c.SetDeadline(time.Now().Add(imageTimeout))
	if err := writePacket(c, Reply{Ready: true}); err != nil {
		return Reply{Error: "전송 준비 실패"}
	}
	r.Image = make([]byte, r.Size)
	if _, err := io.ReadFull(c, r.Image); err != nil {
		return Reply{Error: "전송 중단"}
	}
	if _, _, err := DecodeImage(r.Image); err != nil {
		return Reply{Error: "손상되었거나 너무 큰 이미지입니다"}
	}
	return h.handle(r, false)
}

func (h *hub) payload(images bool) Reply {
	out := Reply{ID: h.revision, Text: h.text}
	if images && len(h.image) > 0 {
		out.Image = h.image
		out.Size = len(h.image)
	}
	return out
}
