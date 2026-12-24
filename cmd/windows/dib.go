package main

import (
	"clipbridge/core"
	"encoding/binary"
	"image"
	"image/draw"
)

// Legacy CF_DIB uses bottom-up BGR rows padded to four bytes. Offer the
// original PNG alongside it for applications that support transparency.
func dib(data []byte) ([]byte, bool, error) {
	src, format, err := core.DecodeImage(data)
	if err != nil {
		return nil, false, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	stride := (w*3 + 3) &^ 3
	buf := make([]byte, 40+stride*h)
	le := binary.LittleEndian
	le.PutUint32(buf, 40)
	le.PutUint32(buf[4:], uint32(w))
	le.PutUint32(buf[8:], uint32(h))
	le.PutUint16(buf[12:], 1)
	le.PutUint16(buf[14:], 24)
	le.PutUint32(buf[20:], uint32(stride*h))
	row := image.NewRGBA(image.Rect(0, 0, w, 1))
	for y := 0; y < h; y++ {
		draw.Draw(row, row.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(row, row.Bounds(), src, image.Pt(0, y), draw.Over)
		target := buf[40+(h-1-y)*stride:]
		for x := 0; x < w; x++ {
			r := row.Pix[4*x:]
			target[3*x], target[3*x+1], target[3*x+2] = r[2], r[1], r[0]
		}
	}
	return buf, format == "png", nil
}
