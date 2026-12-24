package main

import (
	"bytes"
	"clipbridge/core"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
)

var errDIB = errors.New("지원하지 않는 클립보드 이미지 형식입니다")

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

func scaleNRGBA(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW == dstW && srcH == dstH {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := y * srcH / dstH
		for x := 0; x < dstW; x++ {
			sx := x * srcW / dstW
			si := src.PixOffset(b.Min.X+sx, b.Min.Y+sy)
			di := dst.PixOffset(x, y)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

func encodeBoundedImage(img *image.NRGBA, hasAlpha bool) ([]byte, error) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	scale := math.Min(1.0, math.Min(8192.0/float64(max(w, h)), math.Sqrt(float64(core.MaxPixels)/float64(w*h))))
	cur := img
	if scale < 1.0 {
		cur = scaleNRGBA(img, max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale)))
	}
	for attempt := 0; attempt < 4; attempt++ {
		var out bytes.Buffer
		if err := png.Encode(&out, cur); err == nil && out.Len() <= core.MaxImage {
			return out.Bytes(), nil
		}
		if !hasAlpha {
			out.Reset()
			if err := jpeg.Encode(&out, cur, &jpeg.Options{Quality: 94}); err == nil && out.Len() <= core.MaxImage {
				return out.Bytes(), nil
			}
		}
		cw, ch := cur.Bounds().Dx(), cur.Bounds().Dy()
		cur = scaleNRGBA(cur, max(1, cw*2/3), max(1, ch*2/3))
	}
	return nil, errDIB
}

func normalizeClipboardPNG(data []byte) ([]byte, error) {
	if _, _, err := core.DecodeImage(data); err == nil {
		return data, nil
	}
	if len(data) == 0 || len(data) > 64<<20 {
		return nil, errDIB
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16384 || cfg.Height > 16384 {
		return nil, errDIB
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errDIB
	}
	b := src.Bounds()
	nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(nrgba, nrgba.Bounds(), src, b.Min, draw.Src)
	return encodeBoundedImage(nrgba, true)
}

func encodeDIB(raw []byte) ([]byte, error) {
	if len(raw) < 40 || len(raw) > 128<<20 {
		return nil, errDIB
	}
	le := binary.LittleEndian
	headerSize := int(le.Uint32(raw[0:4]))
	if headerSize < 40 || headerSize > len(raw) {
		return nil, errDIB
	}
	w := int(int32(le.Uint32(raw[4:8])))
	rawH := int(int32(le.Uint32(raw[8:12])))
	planes := le.Uint16(raw[12:14])
	bpp := le.Uint16(raw[14:16])
	comp := le.Uint32(raw[16:20])
	topDown := rawH < 0
	h := rawH
	if topDown {
		h = -rawH
	}
	if w < 1 || h < 1 || w > 16384 || h > 16384 || planes != 1 || (bpp != 24 && bpp != 32) || (comp != 0 && comp != 3) {
		return nil, errDIB
	}
	offset := headerSize
	swapRB := false
	if comp == 3 {
		if bpp != 32 {
			return nil, errDIB
		}
		maskPos := 40
		if headerSize == 40 {
			offset += 12
		}
		if maskPos+12 <= len(raw) {
			rMask := le.Uint32(raw[maskPos : maskPos+4])
			bMask := le.Uint32(raw[maskPos+8 : maskPos+12])
			if rMask == 0x000000ff && bMask == 0x00ff0000 {
				swapRB = true
			}
		}
	}
	stride := ((w*int(bpp)/8 + 3) &^ 3)
	if offset+stride*h > len(raw) {
		return nil, errDIB
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	allOpaque := true
	for y := 0; y < h; y++ {
		srcRowIdx := h - 1 - y
		if topDown {
			srcRowIdx = y
		}
		row := raw[offset+srcRowIdx*stride:]
		for x := 0; x < w; x++ {
			if bpp == 24 {
				p := row[3*x:]
				out.SetNRGBA(x, y, color.NRGBA{R: p[2], G: p[1], B: p[0], A: 255})
			} else {
				p := row[4*x:]
				r, g, bCol, a := p[2], p[1], p[0], p[3]
				if swapRB {
					r, bCol = p[0], p[2]
				}
				if a != 0 {
					anyAlpha = true
				}
				if a != 255 {
					allOpaque = false
				}
				out.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: bCol, A: a})
			}
		}
	}
	hasAlpha := false
	if bpp == 32 {
		if !anyAlpha {
			// Legacy GDI 32-bpp DIBs leave the 4th byte at 0 for opaque pixels.
			for i := 3; i < len(out.Pix); i += 4 {
				out.Pix[i] = 255
			}
		} else if !allOpaque {
			hasAlpha = true
		}
	}
	return encodeBoundedImage(out, hasAlpha)
}
