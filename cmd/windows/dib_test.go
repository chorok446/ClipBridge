package main

import (
	"bytes"
	"clipbridge/core"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func testPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestDIB(t *testing.T) {
	b, isPNG, err := dib(testPNG())
	if err != nil || !isPNG || len(b) != 48 || binary.LittleEndian.Uint32(b[8:]) != 2 ||
		!bytes.Equal(b[40:], []byte{255, 255, 255, 0, 0, 0, 255, 0}) {
		t.Fatal("incorrect BGR, alpha, scan order or row alignment")
	}
	if _, _, err = dib([]byte("invalid")); err == nil {
		t.Fatal("invalid image")
	}

	encoded, err := encodeDIB(b)
	if err != nil {
		t.Fatalf("encodeDIB 24-bit: %v", err)
	}
	decoded, format, err := core.DecodeImage(encoded)
	if err != nil || format != "png" {
		t.Fatalf("decode round-trip: %v %s", err, format)
	}
	r0, g0, b0, a0 := decoded.At(0, 0).RGBA()
	r1, g1, b1, a1 := decoded.At(0, 1).RGBA()
	if r0>>8 != 255 || g0 != 0 || b0 != 0 || a0>>8 != 255 || r1>>8 != 255 || g1>>8 != 255 || b1>>8 != 255 || a1>>8 != 255 {
		t.Fatal("24-bit DIB pixel mismatch")
	}

	// 32-bit GDI zero-alpha DIB should become opaque.
	gdi32 := make([]byte, 40+4)
	le := binary.LittleEndian
	le.PutUint32(gdi32[0:], 40)
	le.PutUint32(gdi32[4:], 1)
	le.PutUint32(gdi32[8:], 1)
	le.PutUint16(gdi32[12:], 1)
	le.PutUint16(gdi32[14:], 32)
	copy(gdi32[40:], []byte{0x10, 0x20, 0x30, 0x00})
	enc32, err := encodeDIB(gdi32)
	if err != nil {
		t.Fatalf("encodeDIB 32-bit: %v", err)
	}
	dec32, _, err := core.DecodeImage(enc32)
	if err != nil {
		t.Fatal(err)
	}
	cr, cg, cb, ca := dec32.At(0, 0).RGBA()
	if cr>>8 != 0x30 || cg>>8 != 0x20 || cb>>8 != 0x10 || ca>>8 != 0xff {
		t.Fatalf("32-bit GDI pixel mismatch: %x %x %x %x", cr>>8, cg>>8, cb>>8, ca>>8)
	}
}
