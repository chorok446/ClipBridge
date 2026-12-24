package main

import (
	"bytes"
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
}
