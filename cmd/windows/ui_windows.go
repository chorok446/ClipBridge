//go:build windows

package main

import (
	"clipbridge/core"
	"fmt"
	"math"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The window is laid out in 96-DPI units and scaled when drawn. Interactive parts
// are standard buttons, edits and a list box with owner-drawn looks, so keyboard
// focus and screen readers keep working.
const (
	clientW   = 480
	clientMax = 784
	clientMin = 600

	pagePair     = 1
	pageHome     = 2
	pageSettings = 4

	stylePrimary = iota
	styleSoft
	styleDanger
	styleIcon
	styleLink
	styleTarget
	styleToggle
	styleSlabToggle

	idPair       = 1
	idCancel     = 2 // Sent by the Esc key
	idSend       = 3
	idForget     = 5
	idAutoSend   = 6
	idAutoStart  = 7
	idReceive    = 8
	idHistClear  = 11
	idHistoryBox = 12
	idTargetBox  = 15
	idSendFile   = 16
	idOpenFolder = 17
	idUpdate     = 18
	idSettings   = 20
	idBack       = 21
	idKeepOpen   = 22
	idStopFiles  = 23
	idFirstItem  = 1000
)

type rect struct{ L, T, R, B int32 }

type palette struct {
	bg, ink, muted, line, soft, slab, slabMuted, accent, onAccent, red, off uint32
}

var (
	light = palette{0xffffff, 0x12211f, 0x566764, 0xdfe6e4, 0xeef3f2, 0x006958, 0xcfe6e1, 0x006958, 0xffffff, 0xa63429, 0x8a9a97}
	night = palette{0x0f1716, 0xedf4f2, 0xa3b4b1, 0x27322f, 0x1a2523, 0x00574a, 0xc3e0da, 0x7fd6c5, 0x06231e, 0xff9d92, 0x7d8c89}
	warn  = palette{slab: 0xffd54a, ink: 0x2a2100, slabMuted: 0x2a2100}

	gdip     = syscall.NewLazyDLL("gdiplus.dll")
	dwm      = syscall.NewLazyDLL("dwmapi.dll")
	theme    = light
	dark     bool
	dpi      = 96
	clientH  = clientMax // Shrinks with the screen; the history list gives way.
	fonts    = map[[2]int]uintptr{}
	brushes  []uintptr
	bgBrush  uintptr
	boxBrush uintptr

	page       = pagePair
	online     = true
	hostIP     string
	hubName    string
	statusText string
	targetID   string
	autoStart  bool
	keepOpen   = true

	buttons         []*button
	ipBox, codeBox  uintptr
	list            uintptr
	listProc        uintptr
	historyItems    []core.HistoryItem
	wheel           int // Unused part of a mouse wheel turn
	deviceItems     []core.DeviceInfo
	transfer        *core.Transfer // Files on their way, or nil
	listProcPointer = syscall.NewCallback(listHandler)
)

type button struct {
	id, page, style int
	x, y, w, h      int // A negative y counts from the bottom edge.
	glyph           glyph
	text            func() string
	on              func() bool
	handle          uintptr
}

func s(n int) int32 { return int32(n * dpi / 96) }

func argb(c uint32) uintptr     { return uintptr(0xff000000 | c) }
func colorref(c uint32) uintptr { return uintptr(c>>16&0xff | c&0xff00 | c&0xff<<16) }

func font(size, weight int) uintptr {
	key := [2]int{size, weight}
	face := "Segoe UI"
	if !core.English {
		face = "Malgun Gothic"
	}
	if f := fonts[key]; f != 0 {
		return f
	}
	name := str(face)
	f, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-s(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(name))) // 5: ClearType. Natural widths (6) smear bold Korean.
	runtime.KeepAlive(name)
	fonts[key] = f
	return f
}

// canvas draws into a memory bitmap, so nothing flickers on screen.
type canvas struct{ dc, graphics uintptr }

func paintInto(target uintptr, w, h int32, draw func(canvas)) {
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(target)
	bitmap, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(target, uintptr(w), uintptr(h))
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, bitmap)
	gdi.NewProc("SetBkMode").Call(dc, 1)
	c := canvas{dc: dc}
	gdip.NewProc("GdipCreateFromHDC").Call(dc, uintptr(unsafe.Pointer(&c.graphics)))
	gdip.NewProc("GdipSetSmoothingMode").Call(c.graphics, 4)
	draw(c)
	gdip.NewProc("GdipDeleteGraphics").Call(c.graphics)
	gdi.NewProc("BitBlt").Call(target, 0, 0, uintptr(w), uintptr(h), dc, 0, 0, 0x00cc0020)
	gdi.NewProc("SelectObject").Call(dc, old)
	gdi.NewProc("DeleteObject").Call(bitmap)
	gdi.NewProc("DeleteDC").Call(dc)
}

// Coordinates are in pixels from here on.
func (c canvas) fill(x, y, w, h int32, color uint32) {
	r := rect{x, y, x + w, y + h}
	brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(colorref(color))
	user.NewProc("FillRect").Call(c.dc, uintptr(unsafe.Pointer(&r)), brush)
	gdi.NewProc("DeleteObject").Call(brush)
}

// round fills a rounded rectangle, or outlines it when width is not zero.
func (c canvas) round(x, y, w, h, radius int32, color uint32, width int32) {
	var path, tool uintptr
	gdip.NewProc("GdipCreatePath").Call(0, uintptr(unsafe.Pointer(&path)))
	d := 2 * radius
	arc := func(ax, ay int32, start float32) {
		gdip.NewProc("GdipAddPathArcI").Call(path, uintptr(ax), uintptr(ay), uintptr(d), uintptr(d),
			uintptr(math.Float32bits(start)), uintptr(math.Float32bits(90)))
	}
	arc(x, y, 180)
	arc(x+w-d, y, 270)
	arc(x+w-d, y+h-d, 0)
	arc(x, y+h-d, 90)
	gdip.NewProc("GdipClosePathFigure").Call(path)
	if width == 0 {
		gdip.NewProc("GdipCreateSolidFill").Call(argb(color), uintptr(unsafe.Pointer(&tool)))
		gdip.NewProc("GdipFillPath").Call(c.graphics, tool, path)
		gdip.NewProc("GdipDeleteBrush").Call(tool)
	} else {
		gdip.NewProc("GdipCreatePen1").Call(argb(color), uintptr(math.Float32bits(float32(width))), 2, uintptr(unsafe.Pointer(&tool)))
		gdip.NewProc("GdipDrawPath").Call(c.graphics, tool, path)
		gdip.NewProc("GdipDeletePen").Call(tool)
	}
	gdip.NewProc("GdipDeletePath").Call(path)
}

// icon draws a line icon in a size×size square centered in the given box.
func (c canvas) icon(g glyph, x, y, w, h, size int32, color uint32) {
	var path, pen uintptr
	gdip.NewProc("GdipCreatePath").Call(0, uintptr(unsafe.Pointer(&path)))
	scale := float32(size) / 24
	left, top := float32(x)+float32(w-size)/2, float32(y)+float32(h-size)/2
	for _, stroke := range g {
		points := make([]float32, len(stroke))
		for i := 0; i < len(stroke); i += 2 {
			points[i], points[i+1] = left+stroke[i]*scale, top+stroke[i+1]*scale
		}
		gdip.NewProc("GdipStartPathFigure").Call(path)
		gdip.NewProc("GdipAddPathLine2").Call(path, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)/2))
	}
	gdip.NewProc("GdipCreatePen1").Call(argb(color), uintptr(math.Float32bits(1.8*scale)), 2, uintptr(unsafe.Pointer(&pen)))
	gdip.NewProc("GdipSetPenLineCap197819").Call(pen, 2, 2, 2) // Round ends and corners
	gdip.NewProc("GdipSetPenLineJoin").Call(pen, 2)
	gdip.NewProc("GdipDrawPath").Call(c.graphics, pen, path)
	gdip.NewProc("GdipDeletePen").Call(pen)
	gdip.NewProc("GdipDeletePath").Call(path)
}

const (
	alignLeft   = 0x8824 // VCENTER | SINGLELINE | NOPREFIX | END_ELLIPSIS
	alignCenter = alignLeft | 1
	wrapText    = 0x0810 // WORDBREAK | NOPREFIX
)

func (c canvas) text(value string, x, y, w, h int32, f uintptr, color uint32, format uintptr) {
	gdip.NewProc("GdipFlush").Call(c.graphics, 1)
	gdi.NewProc("SelectObject").Call(c.dc, f)
	gdi.NewProc("SetTextColor").Call(c.dc, colorref(color))
	r := rect{x, y, x + w, y + h}
	p := str(value)
	user.NewProc("DrawTextW").Call(c.dc, uintptr(unsafe.Pointer(p)), ^uintptr(0), uintptr(unsafe.Pointer(&r)), format)
	runtime.KeepAlive(p)
}

func textWidth(dc uintptr, value string, f uintptr) int32 {
	gdi.NewProc("SelectObject").Call(dc, f)
	words, _ := syscall.UTF16FromString(value)
	var size struct{ W, H int32 }
	gdi.NewProc("GetTextExtentPoint32W").Call(dc, uintptr(unsafe.Pointer(&words[0])), uintptr(len(words)-1), uintptr(unsafe.Pointer(&size)))
	return size.W
}

func onOff(name string, on bool) string {
	if on {
		return name + ", " + core.T("켜짐")
	}
	return name + ", " + core.T("꺼짐")
}

func buildControls() {
	add := func(b *button) { buttons = append(buttons, b) }
	fixed := func(ko string) func() string { return func() string { return core.T(ko) } }

	add(&button{id: idPair, page: pagePair, style: stylePrimary, x: 24, y: 326, w: 432, h: 48, text: fixed("연결하기")})

	add(&button{id: idAutoSend, page: pageHome, style: styleSlabToggle, x: 384, y: 121, w: 52, h: 32, text: fixed("자동 보내기"), on: func() bool { return sending }})
	add(&button{id: idReceive, page: pageHome, style: styleSlabToggle, x: 384, y: 187, w: 52, h: 32, text: fixed("자동 받기"), on: func() bool { return enabled }})
	add(&button{id: idSend, page: pageHome, style: stylePrimary, x: 24, y: 260, w: 211, h: 48, glyph: glyphUp, text: fixed("복사본 보내기")})
	add(&button{id: idSendFile, page: pageHome, style: styleSoft, x: 245, y: 260, w: 211, h: 48, glyph: glyphFile, text: fixed("파일 보내기")})
	add(&button{id: idTargetBox, page: pageHome, style: styleTarget, x: 20, y: 314, w: 436, h: 36, text: func() string {
		return core.T("파일과 링크 받을 기기") + "  " + targetName()
	}})
	add(&button{id: idHistClear, page: pageHome, style: styleLink, x: 376, y: 366, w: 80, h: 36, text: fixed("비우기")})
	add(&button{id: idStopFiles, page: pageHome, style: styleLink, x: 336, y: -50, w: 72, h: 44, text: fixed("취소")})
	add(&button{id: idSettings, page: pageHome, style: styleIcon, x: 416, y: -50, w: 44, h: 44, glyph: glyphSettings, text: fixed("설정")})

	add(&button{id: idBack, page: pageSettings, style: styleIcon, x: 12, y: 14, w: 44, h: 44, glyph: glyphBack, text: fixed("뒤로")})
	add(&button{id: idUpdate, page: pageSettings, style: styleSoft, x: 336, y: 106, w: 120, h: 44, text: func() string {
		if updateVersion != "" {
			return core.T("설치")
		}
		return core.T("확인")
	}})
	add(&button{id: idAutoStart, page: pageSettings, style: styleToggle, x: 404, y: 216, w: 52, h: 32, text: fixed("Windows 시작할 때 실행"), on: func() bool { return autoStart }})
	add(&button{id: idKeepOpen, page: pageSettings, style: styleToggle, x: 404, y: 280, w: 52, h: 32, text: fixed("창을 닫아도 계속 실행"), on: func() bool { return keepOpen }})
	add(&button{id: idOpenFolder, page: pageSettings, style: styleSoft, x: 336, y: 376, w: 120, h: 44, text: fixed("폴더 열기")})
	add(&button{id: idForget, page: pageSettings, style: styleDanger, x: 336, y: 474, w: 120, h: 44, text: fixed("연결 삭제")})
	add(&button{id: cmdQuit, page: pageSettings, style: styleSoft, x: 336, y: -66, w: 120, h: 44, text: fixed("앱 종료")})

	// Creation order is the Tab order.
	ipBox = child("EDIT", core.T("허브 IP"), tabStop|0x80, 0)
	setLabel(ipBox, "")
	codeBox = child("EDIT", "", tabStop|0x80, 0)
	for _, b := range buttons {
		b.handle = child("BUTTON", b.text(), tabStop|0x0b, b.id) // BS_OWNERDRAW
		if b.id == idHistClear {
			// OWNERDRAWFIXED | HASSTRINGS | NOTIFY | NOINTEGRALHEIGHT. Rows show the scroll position.
			list = child("LISTBOX", core.T("최근 공유"), tabStop|0x0151, idHistoryBox)
			listProc, _, _ = user.NewProc("SetWindowLongPtrW").Call(list, ^uintptr(3), listProcPointer)
		}
	}
	applyTheme()
	layout()
}

func child(kind, text string, style, id int) uintptr {
	k, t := str(kind), str(text)
	handle, _, _ := create.Call(0, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(t)), 0x40000000|uintptr(style), 0, 0, 10, 10, window, uintptr(id), instance, 0)
	runtime.KeepAlive(k)
	runtime.KeepAlive(t)
	return handle
}

func setLabel(w uintptr, value string) {
	p := str(value)
	setText.Call(w, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}

// layout places every control for the current DPI and shows those of the current page.
func layout() {
	for _, f := range fonts {
		gdi.NewProc("DeleteObject").Call(f)
	}
	clear(fonts)
	place := func(w uintptr, x, y, width, height int) {
		user.NewProc("MoveWindow").Call(w, uintptr(s(x)), uintptr(s(y)), uintptr(s(width)), uintptr(s(height)), 0)
	}
	for _, b := range buttons {
		y := b.y
		if y < 0 {
			y += clientH
		}
		place(b.handle, b.x, y, b.w, b.h)
	}
	place(ipBox, 40, 176, 400, 26)
	place(codeBox, 40, 266, 400, 26)
	for _, w := range []uintptr{ipBox, codeBox} {
		send.Call(w, wmSetFont, font(16, 400), 0)
	}
	place(list, 24, 406, 432, clientH-468)
	send.Call(list, 0x01a0, 0, uintptr(s(61))) // LB_SETITEMHEIGHT
	refresh()
}

// refresh updates visibility, spoken names and pixels after any state change.
func refresh() {
	if connected && page == pagePair {
		page = pageHome
	} else if !connected {
		page = pagePair
	}
	for _, b := range buttons {
		shown := b.page == page
		if b.id == idHistClear {
			shown = shown && len(historyItems) > 0
		}
		if b.id == idStopFiles {
			shown = shown && transfer != nil
		}
		name := b.text()
		if b.on != nil {
			name = onOff(name, b.on())
		}
		setLabel(b.handle, name)
		visible(b.handle, shown)
	}
	visible(ipBox, page == pagePair)
	visible(codeBox, page == pagePair)
	visible(list, page == pageHome && len(historyItems) > 0)
	user.NewProc("RedrawWindow").Call(window, 0, 0, 0x0085) // INVALIDATE | ERASE | ALLCHILDREN
	updateTray()
}

func open(next int) {
	page = next
	statusText = ""
	refresh()
	first := map[int]int{pageHome: idSend, pageSettings: idBack}[next]
	for _, b := range buttons {
		if b.id == first {
			user.NewProc("SetFocus").Call(b.handle)
		}
	}
}

func setStatus(value string) {
	statusText = value
	user.NewProc("InvalidateRect").Call(window, 0, 0)
}

func shortName(name string) string {
	if i := strings.LastIndex(name, " · "); i >= 0 {
		return name[i+len(" · "):]
	}
	return name
}

func targetName() string {
	for _, d := range deviceItems {
		if d.ID == targetID {
			return shortName(d.Name)
		}
	}
	return core.T("모든 기기")
}

func slabColors() palette {
	if !online {
		return warn
	}
	p := theme
	p.ink = 0xffffff
	return p
}

func paintWindow(target uintptr) {
	paintInto(target, s(clientW), s(clientH), func(c canvas) {
		c.fill(0, 0, s(clientW), s(clientH), theme.bg)
		text := func(value string, x, y, w, h, size, weight int, color uint32, format uintptr) {
			c.text(value, s(x), s(y), s(w), s(h), font(size, weight), color, format)
		}
		row := func(title, note string, y int, color, muted uint32) {
			if note == "" {
				text(title, 24, y, 300, 44, 15, 600, color, alignLeft)
				return
			}
			text(title, 24, y, 300, 22, 15, 600, color, alignLeft)
			text(note, 24, y+22, 300, 20, 13, 400, muted, alignLeft)
		}
		switch page {
		case pagePair:
			text(core.T("Mac 허브에 연결"), 24, 24, 432, 32, 22, 700, theme.ink, alignLeft)
			text(core.T("Mac의 ClipBridge에서 ‘기기 추가’를 누르고, 표시된 IP와 연결 코드를 입력하세요."), 24, 64, 432, 60, 15, 400, theme.muted, wrapText)
			text(core.T("허브 IP"), 24, 138, 432, 22, 14, 600, theme.ink, alignLeft)
			c.round(s(24), s(164), s(432), s(48), s(12), theme.soft, 0)
			text(core.T("연결 코드"), 24, 228, 432, 22, 14, 600, theme.ink, alignLeft)
			c.round(s(24), s(254), s(432), s(48), s(12), theme.soft, 0)
			text(statusText, 24, 390, 432, 60, 14, 400, theme.accent, wrapText)
		case pageHome:
			p := slabColors()
			c.round(s(24), s(20), s(432), s(226), s(20), p.slab, 0)
			headline := core.T("허브에 연결할 수 없습니다")
			if online {
				headline = fmt.Sprintf(core.T("%s에 연결됨"), hubTitle())
			}
			text(headline, 44, 36, 392, 34, 24, 700, p.ink, alignLeft)
			text(statusText, 44, 72, 392, 22, 14, 400, p.slabMuted, alignLeft)
			for i, r := range [][2]string{{"자동 보내기", "복사하면 다른 기기로 보냅니다"}, {"자동 받기", "다른 기기에서 복사한 내용을 받습니다"}} {
				y := 104 + 66*i
				c.fill(s(44), s(y), s(392), max(1, s(1)), blend(p.slab, p.ink, 22))
				text(core.T(r[0]), 44, y+11, 330, 22, 15, 600, p.ink, alignLeft)
				text(core.T(r[1]), 44, y+33, 330, 20, 13, 400, p.slabMuted, alignLeft)
			}
			text(core.T("최근 공유"), 24, 368, 300, 32, 17, 700, theme.ink, alignLeft)
			if len(historyItems) == 0 {
				text(core.T("아직 공유한 내용이 없습니다. 복사한 글, 링크, 사진, 파일이 여기에 표시됩니다."), 24, 408, 432, 60, 14, 400, theme.muted, wrapText)
			}
			c.fill(s(24), s(clientH-56), s(432), max(1, s(1)), theme.line)
			if transfer != nil {
				c.fill(s(24), s(clientH-57), s(432*transfer.Percent/100), s(3), theme.accent)
				text(transferSummary(), 24, clientH-50, 308, 44, 13, 400, theme.ink, alignLeft)
			} else {
				text(core.T("창에 파일을 끌어 놓아도 보냅니다"), 24, clientH-50, 380, 44, 13, 400, theme.muted, alignLeft)
			}
		case pageSettings:
			text(core.T("설정"), 60, 14, 380, 44, 22, 700, theme.ink, alignLeft)
			group := func(name string, y int) { text(name, 24, y, 432, 22, 14, 700, theme.accent, alignLeft) }
			group(core.T("업데이트"), 78)
			if updateVersion != "" {
				row(fmt.Sprintf(core.T("새 버전 %s"), updateVersion), core.T("설치하면 앱이 다시 시작됩니다"), 107, theme.ink, theme.muted)
			} else {
				row(fmt.Sprintf(core.T("버전 %s"), core.Version), "", 106, theme.ink, theme.muted)
			}
			group(core.T("실행"), 180)
			row(core.T("Windows 시작할 때 실행"), core.T("시스템 트레이에서 조용히 시작합니다"), 210, theme.ink, theme.muted)
			c.fill(s(24), s(263), s(432), max(1, s(1)), theme.line)
			row(core.T("창을 닫아도 계속 실행"), core.T("끄면 창을 닫을 때 앱도 종료합니다"), 274, theme.ink, theme.muted)
			group(core.T("받은 파일"), 346)
			row(core.T("다운로드\\ClipBridge"), "", 376, theme.ink, theme.muted)
			group(core.T("연결"), 444)
			row(hubTitle(), hostIP, 475, theme.ink, theme.muted)
			text(statusText, 24, clientH-64, 300, 40, 14, 400, theme.muted, wrapText)
		}
	})
}

// The name comes last because a long one is cut off.
func transferSummary() string {
	state := core.T("받는 중 %d%%")
	if transfer.Sending {
		state = core.T("보내는 중 %d%%")
	}
	out := fmt.Sprintf(state, transfer.Percent)
	if transfer.Waiting > 0 {
		out += fmt.Sprintf(core.T(" (대기 %d개)"), transfer.Waiting)
	}
	if transfer.Name != "" {
		out += " · " + transfer.Name
	}
	return out
}

func updateTransfer(now *core.Transfer) {
	toggled := (now == nil) != (transfer == nil)
	transfer = now
	if toggled {
		refresh() // The cancel button comes or goes.
	} else {
		user.NewProc("InvalidateRect").Call(window, 0, 0)
	}
}

func hubTitle() string {
	if hubName != "" {
		return hubName
	}
	return core.T("허브")
}

func blend(a, b uint32, percent uint32) uint32 {
	mix := func(shift uint32) uint32 {
		return ((a>>shift&0xff)*(100-percent) + (b>>shift&0xff)*percent) / 100 << shift
	}
	return mix(16) | mix(8) | mix(0)
}

type drawItem struct {
	Type, ID, Item, Action, State uint32
	Window, DC                    uintptr
	Rect                          rect
	Data                          uintptr
}

func drawControl(d *drawItem) {
	if d.ID == idHistoryBox {
		drawHistory(d)
		return
	}
	for _, b := range buttons {
		if b.id == int(d.ID) {
			drawButton(b, d)
		}
	}
}

func drawButton(b *button, d *drawItem) {
	w, h := d.Rect.R-d.Rect.L, d.Rect.B-d.Rect.T
	pressed := d.State&1 != 0
	focused := d.State&0x10 != 0 && d.State&0x200 == 0
	paintInto(d.DC, w, h, func(c canvas) {
		ground, ink := theme.bg, theme.ink
		if b.style == styleSlabToggle {
			p := slabColors()
			ground, ink = p.slab, p.ink
		}
		c.fill(0, 0, w, h, ground)
		face := theme.soft
		switch b.style {
		case stylePrimary:
			face, ink = theme.accent, theme.onAccent
		case styleDanger:
			ink = theme.red
		case styleLink:
			ink = theme.accent
		}
		if b.id == idUpdate && updateVersion != "" {
			face, ink = theme.accent, theme.onAccent
		}
		if pressed {
			face = blend(face, ink, 14)
		}
		label := b.text()
		switch b.style {
		case stylePrimary, styleSoft, styleDanger:
			c.round(0, 0, w-1, h-1, s(12), face, 0)
			f := font(15, 700)
			if b.glyph == nil {
				c.text(label, s(6), 0, w-s(12), h, f, ink, alignCenter)
				break
			}
			total := s(26) + min(textWidth(c.dc, label, f), w-s(44))
			x := (w - total) / 2
			c.icon(b.glyph, x-s(1), 0, s(20), h, s(20), ink)
			c.text(label, x+s(26), 0, total-s(26)+s(2), h, f, ink, alignLeft)
		case styleIcon:
			if pressed {
				c.round(0, 0, w-1, h-1, s(12), face, 0)
			}
			c.icon(b.glyph, 0, 0, w, h, s(22), ink)
		case styleLink:
			c.text(label, 0, 0, w, h, font(14, 600), ink, alignLeft|2)
		case styleTarget:
			lead := core.T("파일과 링크 받을 기기") + "  "
			f := font(14, 400)
			x := s(4)
			n := textWidth(c.dc, lead, f)
			c.text(lead, x, 0, n+s(2), h, f, theme.muted, alignLeft)
			bold := font(14, 700)
			name := targetName()
			m := min(textWidth(c.dc, name, bold)+s(2), w-x-n-s(26))
			c.text(name, x+n, 0, m, h, bold, theme.ink, alignLeft)
			c.icon(glyphDown, x+n+m+s(3), s(1), s(16), h, s(16), theme.ink)
		case styleToggle, styleSlabToggle:
			drawToggle(c, w, h, b.on(), b.style == styleSlabToggle, ground, ink)
		}
		if focused {
			ring := theme.accent
			if b.style == stylePrimary {
				ring = theme.onAccent
			} else if b.style == styleSlabToggle {
				ring = ink
			}
			inset := s(1)
			c.round(inset, inset, w-1-2*inset, h-1-2*inset, min(s(11), h/2-inset-1), ring, max(1, s(1)))
		}
	})
}

func drawToggle(c canvas, w, h int32, on, slab bool, ground, ink uint32) {
	track, knob := theme.accent, theme.onAccent
	if slab {
		track, knob = ink, ground
	}
	tw, th, edge := s(44), s(24), max(1, s(2))
	x, y := (w-tw)/2, (h-th)/2
	size := s(14)
	kx := x + tw - size - s(5)
	if on {
		c.round(x, y, tw, th, th/2, track, 0)
	} else {
		if !slab {
			track = theme.off
		}
		c.round(x+edge/2, y+edge/2, tw-edge, th-edge, (th-edge)/2, track, edge)
		knob = track
		kx = x + s(5)
	}
	c.round(kx, y+(th-size)/2, size, size, size/2, knob, 0)
}

func ago(at int64) string {
	minutes := int(time.Since(time.Unix(at, 0)).Minutes())
	switch {
	case minutes < 1:
		return core.T("방금")
	case minutes < 60:
		return fmt.Sprintf(core.T("%d분 전"), minutes)
	}
	return fmt.Sprintf(core.T("%d시간 전"), minutes/60)
}

func source(it core.HistoryItem) string {
	if it.From == "" {
		return core.T("이 PC")
	}
	return shortName(it.From)
}

func drawHistory(d *drawItem) {
	i := int(int32(d.Item))
	if i < 0 || i >= len(historyItems) {
		return
	}
	it := historyItems[i]
	w, h := d.Rect.R-d.Rect.L, d.Rect.B-d.Rect.T
	// Draw at the origin of a private bitmap, then move it to the item's place.
	gdi.NewProc("SetViewportOrgEx").Call(d.DC, uintptr(d.Rect.L), uintptr(d.Rect.T), 0)
	paintInto(d.DC, w, h, func(c canvas) {
		c.fill(0, 0, w, h, theme.bg)
		if i > 0 {
			c.fill(0, 0, w, max(1, s(1)), theme.line)
		}
		if d.State&0x10 != 0 && d.State&0x200 == 0 {
			c.round(s(1), s(3), w-s(3), h-s(6), s(10), theme.accent, max(1, s(1)))
		}
		kind := map[string]glyph{"link": glyphLink, "image": glyphImage, "file": glyphFile}[it.Kind]
		if kind == nil {
			kind = glyphText
		}
		c.round(s(6), (h-s(36))/2, s(36), s(36), s(10), theme.soft, 0)
		c.icon(kind, s(6), 0, s(36), h, s(20), theme.accent)
		wide := w - s(56) - s(48)
		c.text(it.Preview, s(56), s(9), wide, s(22), font(15, 400), theme.ink, alignLeft)
		c.text(source(it)+" · "+ago(it.At), s(56), s(31), wide, s(20), font(13, 400), theme.muted, alignLeft)
		if it.Kind == "file" {
			c.icon(glyphSave, w-s(48), 0, s(36), h, s(20), theme.accent)
		} else if it.URL != "" {
			c.icon(glyphOpen, w-s(48), 0, s(36), h, s(20), theme.accent)
		}
		drawThumb(c, d.Rect.T, w, h)
	})
	gdi.NewProc("SetViewportOrgEx").Call(d.DC, 0, 0, 0)
}

// drawThumb paints the part of a slim scroll position mark that crosses one row.
func drawThumb(c canvas, top, w, h int32) {
	var area rect
	user.NewProc("GetClientRect").Call(list, uintptr(unsafe.Pointer(&area)))
	total := int32(len(historyItems)) * h
	if area.B <= 0 || total <= area.B {
		return
	}
	first, _, _ := send.Call(list, 0x018e, 0, 0) // LB_GETTOPINDEX
	length := area.B * area.B / total
	start := (area.B - length) * int32(first) * h / (total - area.B)
	start = min(start, area.B-length)
	c.round(w-s(4), start-top, s(4), length, s(2), blend(theme.bg, theme.muted, 45), 0)
}

func updateHistory(items []core.HistoryItem) {
	top, _, _ := send.Call(list, 0x018e, 0, 0) // LB_GETTOPINDEX
	sel, _, _ := send.Call(list, 0x0188, 0, 0)
	historyItems = items
	send.Call(list, 0x000b, 0, 0) // WM_SETREDRAW
	send.Call(list, 0x0184, 0, 0)
	for _, it := range items {
		line := str(it.Preview + ", " + source(it) + ", " + ago(it.At))
		send.Call(list, 0x0180, 0, uintptr(unsafe.Pointer(line)))
		runtime.KeepAlive(line)
	}
	send.Call(list, 0x0197, top, 0)
	if int(int32(sel)) >= 0 {
		send.Call(list, 0x0186, sel, 0)
	}
	send.Call(list, 0x000b, 1, 0)
	refresh()
}

// Click or Enter copies text and images and saves files. The arrow opens a link elsewhere.
func activate(i int, arrow bool) {
	if i < 0 || i >= len(historyItems) {
		return
	}
	it := historyItems[i]
	switch {
	case it.Kind == "file":
		client.Do(core.Command{Op: "getFile", ItemID: it.ID})
	case arrow && it.URL != "":
		client.Do(core.Command{Op: "openLink", Text: it.URL, Target: targetID})
	default:
		client.Do(core.Command{Op: "get", ItemID: it.ID})
	}
}

func listHandler(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	first, _, _ := user.NewProc("CallWindowProcW").Call(listProc, hwnd, 0x018e, 0, 0)
	var r uintptr
	if msg == 0x020a { // WM_MOUSEWHEEL
		wheel += int(int16(w >> 16 & 0xffff))
		steps := wheel / 60
		wheel -= steps * 60
		send.Call(hwnd, 0x0197, uintptr(max(0, int(first)-steps)), 0) // LB_SETTOPINDEX
	} else {
		r, _, _ = user.NewProc("CallWindowProcW").Call(listProc, hwnd, uintptr(msg), w, l)
	}
	if msg == 0x020a || msg == 0x0100 { // The mark moves, so every row changes.
		if now, _, _ := user.NewProc("CallWindowProcW").Call(listProc, hwnd, 0x018e, 0, 0); now != first {
			user.NewProc("InvalidateRect").Call(hwnd, 0, 0)
		}
	}
	if msg == wmLButtonUp {
		at, _, _ := send.Call(hwnd, 0x01a9, 0, l) // LB_ITEMFROMPOINT
		var area rect
		user.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&area)))
		if at>>16&0xffff == 0 {
			activate(int(at&0xffff), int32(int16(l&0xffff)) > area.R-s(48))
		}
	}
	return r
}

func chooseTarget() {
	menu, _, _ := createMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	choices := append([]core.DeviceInfo{{Name: core.T("모든 기기")}}, deviceItems...)
	for i, d := range choices {
		flags := uintptr(0)
		if d.ID == targetID {
			flags = 8 // MF_CHECKED
		}
		name := str(strings.ReplaceAll(d.Name, "&", "&&"))
		appendMenu.Call(menu, flags, uintptr(idFirstItem+i), uintptr(unsafe.Pointer(name)))
		runtime.KeepAlive(name)
	}
	corner := point{s(24), s(350)}
	user.NewProc("ClientToScreen").Call(window, uintptr(unsafe.Pointer(&corner)))
	picked, _, _ := trackMenu.Call(menu, 0x0100, uintptr(corner.X), uintptr(corner.Y), 0, window, 0) // TPM_RETURNCMD
	if i := int(picked) - idFirstItem; i >= 0 && i < len(choices) {
		targetID = choices[i].ID
		refresh()
	}
}

func applyTheme() {
	dark = readDword(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "AppsUseLightTheme", 1) == 0
	setTheme()
}

func setTheme() {
	theme = light
	listTheme := "Explorer"
	if dark {
		theme = night
		listTheme = "DarkMode_Explorer"
	}
	for _, b := range brushes {
		gdi.NewProc("DeleteObject").Call(b)
	}
	bgBrush, _, _ = gdi.NewProc("CreateSolidBrush").Call(colorref(theme.bg))
	boxBrush, _, _ = gdi.NewProc("CreateSolidBrush").Call(colorref(theme.soft))
	brushes = []uintptr{bgBrush, boxBrush}
	themeMenus()
	value := uint32(checkState(dark))
	dwm.NewProc("DwmSetWindowAttribute").Call(window, 20, uintptr(unsafe.Pointer(&value)), 4)
	name := str(listTheme)
	syscall.NewLazyDLL("uxtheme.dll").NewProc("SetWindowTheme").Call(list, uintptr(unsafe.Pointer(name)), 0)
	runtime.KeepAlive(name)
}

func startGraphics() {
	var token uintptr
	input := struct {
		Version           uint32
		Callback          uintptr
		NoThread, NoCodec int32
	}{Version: 1}
	gdip.NewProc("GdiplusStartup").Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&input)), 0)
	if aware := user.NewProc("SetProcessDpiAwarenessContext"); aware.Find() == nil {
		aware.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	}
	lang, _, _ := kernel.NewProc("GetUserDefaultUILanguage").Call()
	core.English = lang&0x3ff != 0x12 // LANG_KOREAN
}

// loadIcon reads an icon drawn by script/icon at the size Windows asks for.
func loadIcon(id, metric uintptr) uintptr {
	size, _, _ := user.NewProc("GetSystemMetrics").Call(metric)
	if get := user.NewProc("GetSystemMetricsForDpi"); get.Find() == nil {
		size, _, _ = get.Call(metric, uintptr(dpi))
	}
	icon, _, _ := user.NewProc("LoadImageW").Call(instance, id, 1, size, size, 0)
	return icon
}

func loadTrayIcons() {
	for i := range trayIcons {
		if old := trayIcons[i]; old != 0 {
			user.NewProc("DestroyIcon").Call(old)
		}
		trayIcons[i] = loadIcon(uintptr(i+1), 49) // SM_CXSMICON
	}
}

// Menus follow the app theme through two unnamed uxtheme functions, available
// since Windows 10 1903. Older versions keep the light menu.
func themeMenus() {
	var major, minor, build uint32
	syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetNtVersionNumbers").Call(uintptr(unsafe.Pointer(&major)), uintptr(unsafe.Pointer(&minor)), uintptr(unsafe.Pointer(&build)))
	if build&0xffff < 18362 {
		return
	}
	library := syscall.NewLazyDLL("uxtheme.dll")
	if library.Load() != nil {
		return
	}
	find := kernel.NewProc("GetProcAddress")
	mode := uintptr(3) // Force light
	if dark {
		mode = 2 // Force dark
	}
	if set, _, _ := find.Call(library.Handle(), 135); set != 0 {
		syscall.SyscallN(set, mode)
	}
	if flush, _, _ := find.Call(library.Handle(), 136); flush != 0 {
		syscall.SyscallN(flush)
	}
}

func openWindow() bool {
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	appIcon = loadIcon(1, 11) // SM_CXICON
	name := str("ClipBridge.Native.Window")
	info := class{Proc: syscall.NewCallback(handler), Instance: instance, Icon: appIcon, SmallIcon: loadIcon(1, 49), Cursor: cursor, Name: name}
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	const style = 0x02ca0000 // CLIPCHILDREN | CAPTION | SYSMENU | MINIMIZEBOX
	window, _, _ = create.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(str("ClipBridge"))), style, 0x80000000, 0x80000000, 500, 800, 0, 0, instance, 0)
	if window == 0 {
		return false
	}
	if get := user.NewProc("GetDpiForWindow"); get.Find() == nil {
		if n, _, _ := get.Call(window); n >= 96 {
			dpi = int(n)
		}
	}
	loadTrayIcons()
	message := str("TaskbarCreated")
	id, _, _ := user.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(message)))
	runtime.KeepAlive(message)
	taskbarCreated = uint32(id)
	fitScreen()
	resize(style)
	buildControls()
	send.Call(window, 0x0127, 0x00010001, 0) // Hide focus rings until the keyboard is used.
	return true
}

// fitScreen lowers the window on small or highly scaled screens.
func fitScreen() {
	var work rect
	if ok, _, _ := user.NewProc("SystemParametersInfoW").Call(0x30, 0, uintptr(unsafe.Pointer(&work)), 0); ok != 0 {
		clientH = min(clientMax, max(clientMin, int(work.B-work.T)*96/dpi-40)) // 40: title bar and frame
	}
}

func resize(style uintptr) {
	frame := rect{0, 0, s(clientW), s(clientH)}
	if adjust := user.NewProc("AdjustWindowRectExForDpi"); adjust.Find() == nil {
		adjust.Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0, uintptr(dpi))
	} else {
		user.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0)
	}
	user.NewProc("SetWindowPos").Call(window, 0, 0, 0, uintptr(frame.R-frame.L), uintptr(frame.B-frame.T), 0x0016) // NOMOVE | NOZORDER | NOACTIVATE
}
