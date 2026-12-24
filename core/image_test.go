package core

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"
	"time"
)

func TestImages(t *testing.T) {
	h, addr := testHub(t)
	phone, pc := connect(t, h, addr), connect(t, h, addr)
	photo := image.NewRGBA(image.Rect(0, 0, 1024, 700))
	rand.New(rand.NewSource(123)).Read(photo.Pix)
	for i := 3; i < len(photo.Pix); i += 4 {
		photo.Pix[i] = 255
	}
	var b bytes.Buffer
	for _, format := range []string{"png", "jpeg"} {
		b.Reset()
		if format == "png" {
			png.Encode(&b, photo)
		} else {
			jpeg.Encode(&b, photo, &jpeg.Options{Quality: 94})
		}
		if b.Len() <= maxPacket {
			t.Fatal("test requires a body larger than the control frame")
		}
		before := pc.send(t, Request{Op: "watch"}).ID
		phone.send(t, Request{Op: "putImage", Image: b.Bytes(), Size: b.Len()})
		for _, r := range []Request{{Op: "get", Images: true}, {Op: "watch", Images: true, After: before}} {
			got := pc.send(t, r)
			if got.Text != "" || !bytes.Equal(got.Image, b.Bytes()) {
				t.Fatal("payload mismatch")
			}
		}
		if got := phone.send(t, Request{Op: "watch", Images: true, After: before}); len(got.Image) > 0 {
			t.Fatal("reflected")
		}
		if got := pc.send(t, Request{Op: "watch", After: before}); len(got.Image) > 0 || got.Text != "" {
			t.Fatal("legacy")
		}
		if got := h.handle(Request{Op: "get", Images: true}, true); got.Size != b.Len() {
			t.Fatal("hub GUI")
		}
		// Local Hub Mac outgoing image upload (Mac -> PC / Galaxy)
		if out := h.handle(Request{Op: "putImage", Image: b.Bytes(), Size: b.Len()}, true); out.Error != "" || out.ID == "" {
			t.Fatalf("local putImage failed: %s", out.Error)
		}
		if got := phone.send(t, Request{Op: "get", Images: true}); !bytes.Equal(got.Image, b.Bytes()) {
			t.Fatal("phone did not receive Mac hub image")
		}
		if out := h.handle(Request{Op: "putImage", Image: []byte("junk"), Size: 4}, true); out.Error == "" {
			t.Fatal("local invalid image accepted")
		}
		// Restore phone as sender for remaining assertions in loop
		phone.send(t, Request{Op: "putImage", Image: b.Bytes(), Size: b.Len()})
		for _, bad := range []Request{
			{Op: "putImage", Token: phone.Token, Image: []byte("junk"), Size: 4},
			{Op: "putImage", Size: MaxImage + 1, Token: phone.Token},
			{Op: "putImage", Size: 4, Image: []byte("junk")},
		} {
			if _, _, err := exchange(addr, phone.Pin, bad); err == nil {
				t.Fatal("invalid upload accepted")
			}
		}
		if !bytes.Equal(pc.send(t, Request{Op: "get", Images: true}).Image, b.Bytes()) {
			t.Fatal("lost previous clipboard")
		}
		h.mu.Lock()
		h.itemUntil = time.Now().Add(-time.Hour)
		h.mu.Unlock()
		if got := h.handle(Request{Op: "get", Images: true}, true); len(got.Image) != 0 || got.Error == "" {
			t.Fatal("expired image")
		}
	}
	b.Reset()
	png.Encode(&b, image.NewGray(image.Rect(0, 0, 8193, 1)))
	if _, _, err := DecodeImage(b.Bytes()); err == nil {
		t.Fatal("wide image accepted")
	}
}
