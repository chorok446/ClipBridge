// Draws the app icon and writes the Windows resources and the macOS icon set.
// Run from the project root: go run ./script/icon
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
)

type point struct{ x, y float64 }

// Same geometry as android/res/drawable/icon.xml, on a 72-unit canvas.
var strokes = [][2]point{
	{{24, 49}, {24, 20}}, {{16, 28}, {24, 20}}, {{24, 20}, {32, 28}},
	{{48, 23}, {48, 52}}, {{40, 44}, {48, 52}}, {{48, 52}, {56, 44}},
}

func distance(p point, s [2]point) float64 {
	dx, dy := s[1].x-s[0].x, s[1].y-s[0].y
	t := math.Max(0, math.Min(1, ((p.x-s[0].x)*dx+(p.y-s[0].y)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(p.x-s[0].x-t*dx, p.y-s[0].y-t*dy)
}

func draw(size int, back color.RGBA, margin float64) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	unit := float64(size) / 72
	width := 5.0
	if size <= 24 {
		width = 8 // Thin lines disappear in the tray.
	} else if size <= 48 {
		width = 6.5
	}
	scale := (72 - 2*margin) / 72
	cover := func(d float64) float64 { return math.Max(0, math.Min(1, 0.5-d*unit)) }
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			p := point{(float64(x) + 0.5) / unit, (float64(y) + 0.5) / unit}
			half, radius := 36-margin, 16*scale
			qx, qy := math.Abs(p.x-36)-half+radius, math.Abs(p.y-36)-half+radius
			tile := cover(math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - radius)
			inner := point{(p.x - margin) / scale, (p.y - margin) / scale}
			near := math.Inf(1)
			for _, s := range strokes {
				near = math.Min(near, distance(inner, s))
			}
			line := cover((near - width/2) * scale)
			mix := func(c uint8) uint8 { return uint8(math.Round(float64(c)*(1-line) + 255*line)) }
			out.SetNRGBA(x, y, color.NRGBA{mix(back.R), mix(back.G), mix(back.B), uint8(math.Round(255 * tile))})
		}
	}
	return out
}

func encode(m image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		log.Fatal(err)
	}
	return b.Bytes()
}

// bitmap encodes a small icon in the classic format, which every shell surface accepts.
func bitmap(m *image.NRGBA) []byte {
	n := m.Rect.Dx()
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, struct {
		Size, Width, Height uint32
		Planes, Bits        uint16
		Rest                [6]uint32
	}{Size: 40, Width: uint32(n), Height: uint32(2 * n), Planes: 1, Bits: 32})
	for y := n - 1; y >= 0; y-- {
		for x := 0; x < n; x++ {
			c := m.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	b.Write(make([]byte, (n+31)/32*4*n)) // The alpha channel replaces the mask.
	return b.Bytes()
}

type resource struct {
	kind, id uint32
	data     []byte
}

const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
<trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security></trustInfo>
<compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application></compatibility>
<application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings><dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2</dpiAwareness></windowsSettings></application>
<dependency><dependentAssembly><assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/></dependentAssembly></dependency>
</assembly>
`

// object builds a COFF file whose .rsrc section the Go linker embeds. Resources must
// be sorted by kind and id. The tree has three levels: kind, id, language.
func object(list []resource) []byte {
	le := binary.LittleEndian
	kinds := [][]resource{}
	for _, r := range list {
		if n := len(kinds); n > 0 && kinds[n-1][0].kind == r.kind {
			kinds[n-1] = append(kinds[n-1], r)
		} else {
			kinds = append(kinds, []resource{r})
		}
	}
	table := func(n int) int { return 16 + 8*n }
	idTables := table(len(kinds))
	langTables := idTables
	for _, k := range kinds {
		langTables += table(len(k))
	}
	entries := langTables + len(list)*table(1)
	payload := entries + 16*len(list)
	section := make([]byte, payload)
	directory := func(at, n int) int { le.PutUint16(section[at+14:], uint16(n)); return at + 16 }
	put := func(at int, id uint32, target int, sub bool) {
		le.PutUint32(section[at:], id)
		if sub {
			target |= 1 << 31
		}
		le.PutUint32(section[at+4:], uint32(target))
	}
	relocations := []int{}
	at, idAt, i := directory(0, len(kinds)), idTables, 0
	for _, k := range kinds {
		put(at, k[0].kind, idAt, true)
		at += 8
		row := directory(idAt, len(k))
		idAt += table(len(k))
		for _, r := range k {
			lang, entry := langTables+i*table(1), entries+16*i
			put(row, r.id, lang, true)
			row += 8
			put(directory(lang, 1), 0x0409, entry, false)
			for len(section)%8 != 0 {
				section = append(section, 0)
			}
			le.PutUint32(section[entry:], uint32(len(section)))
			le.PutUint32(section[entry+4:], uint32(len(r.data)))
			section = append(section, r.data...)
			relocations = append(relocations, entry)
			i++
		}
	}
	for len(section)%4 != 0 {
		section = append(section, 0)
	}
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, le, v) }
	raw := 20 + 40
	w(struct {
		Machine, Sections     uint16
		Time, Symbols, Count  uint32
		Optional, Characteris uint16
	}{Machine: 0x8664, Sections: 1, Symbols: uint32(raw + len(section) + 10*len(relocations)), Count: 1})
	b.WriteString(".rsrc\x00\x00\x00")
	w([]uint32{0, 0, uint32(len(section)), uint32(raw), uint32(raw + len(section)), 0})
	w([]uint16{uint16(len(relocations)), 0})
	w(uint32(0x40000040)) // Initialized data, readable
	b.Write(section)
	for _, r := range relocations {
		w(uint32(r))
		w(uint32(0))
		w(uint16(3)) // IMAGE_REL_AMD64_ADDR32NB
	}
	b.WriteString(".rsrc\x00\x00\x00")
	w(uint32(0))
	w([]uint16{1, 0})
	b.Write([]byte{3, 0}) // Static symbol
	w(uint32(4))          // Empty string table
	return b.Bytes()
}

func main() {
	check := func(err error) {
		if err != nil {
			log.Fatal(err)
		}
	}
	green, gray := color.RGBA{0, 0x69, 0x58, 255}, color.RGBA{0x6b, 0x75, 0x73, 255}
	var icons, groups []resource
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 256}
	for g, back := range []color.RGBA{green, gray} { // 1: app, 2: hub not reachable
		var group bytes.Buffer
		binary.Write(&group, binary.LittleEndian, []uint16{0, 1, uint16(len(sizes))})
		for _, n := range sizes {
			data := []byte(nil)
			if n == 256 {
				data = encode(draw(n, back, 0))
			} else {
				data = bitmap(draw(n, back, 0))
			}
			id := uint32(len(icons) + 1)
			icons = append(icons, resource{3, id, data})
			group.Write([]byte{byte(n), byte(n), 0, 0})
			binary.Write(&group, binary.LittleEndian, []uint16{1, 32})
			binary.Write(&group, binary.LittleEndian, uint32(len(data)))
			binary.Write(&group, binary.LittleEndian, uint16(id))
		}
		groups = append(groups, resource{14, uint32(g + 1), group.Bytes()})
	}
	list := append(append(icons, groups...), resource{24, 1, []byte(manifest)})
	check(os.WriteFile("cmd/windows/resources_windows_amd64.syso", object(list), 0644))

	set := filepath.Join(os.TempDir(), "ClipBridge.iconset")
	check(os.RemoveAll(set))
	check(os.MkdirAll(set, 0755))
	defer os.RemoveAll(set)
	for _, n := range []int{16, 32, 128, 256, 512} {
		check(os.WriteFile(filepath.Join(set, fmt.Sprintf("icon_%dx%d.png", n, n)), encode(draw(n, green, 7)), 0644))
		check(os.WriteFile(filepath.Join(set, fmt.Sprintf("icon_%dx%d@2x.png", n, n)), encode(draw(2*n, green, 7)), 0644))
	}
	if out, err := exec.Command("iconutil", "-c", "icns", set, "-o", "Sources/AppIcon.icns").CombinedOutput(); err != nil {
		log.Fatalf("iconutil: %v %s", err, out)
	}
	if len(os.Args) > 1 { // Optional preview folder
		for _, n := range []int{16, 24, 32, 256} {
			check(os.WriteFile(filepath.Join(os.Args[1], fmt.Sprintf("app%d.png", n)), encode(draw(n, green, 0)), 0644))
			check(os.WriteFile(filepath.Join(os.Args[1], fmt.Sprintf("off%d.png", n)), encode(draw(n, gray, 0)), 0644))
		}
	}
}
