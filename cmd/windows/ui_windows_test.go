//go:build windows

package main

import (
	"clipbridge/core"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Draws every page with sample data. CI uploads the pictures for review.
func TestScreens(t *testing.T) {
	dir := os.Getenv("CLIPBRIDGE_SCREENS")
	if dir == "" {
		t.Skip("set CLIPBRIDGE_SCREENS to a folder")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	startGraphics()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	core.English = false
	if !openWindow() {
		t.Fatal("window")
	}
	defer func() { destroyWin.Call(window); window = 0 }()
	show.Call(window, 1)
	now := time.Now().Unix()
	items := []core.HistoryItem{
		{ID: "1", Kind: "link", Preview: "https://example.org/travel/jeju", URL: "https://example.org", From: "samsung SM-S931N", At: now},
		{ID: "2", Kind: "file", Preview: "회의 자료.pdf (2.4 MB)", From: "Mac · mini", At: now - 200},
		{ID: "3", Kind: "image", Preview: "PNG · 1080×2340 (812 KB)", From: "samsung SM-S931N", At: now - 500},
		{ID: "4", Kind: "text", Preview: "토요일 오후 3시, 2번 출구에서 만나요", At: now - 1300},
		{ID: "5", Kind: "text", Preview: "배송지 주소를 새로 적어 두었어요", From: "Mac · mini", At: now - 2400},
		{ID: "6", Kind: "text", Preview: "여섯 번째 항목", From: "Mac · mini", At: now - 7400},
	}
	devices := []core.DeviceInfo{{ID: "hub", Name: "Mac · mini"}, {ID: "phone", Name: "samsung SM-S931N"}}
	shots := 0
	snap := func(name string) {
		t.Helper()
		user.NewProc("UpdateWindow").Call(window)
		var m message
		for {
			if n, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1); n == 0 {
				break
			}
			user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
		save(t, dir, name, capture(t))
		shots++
	}
	setLook := func(english, night bool, scale, height int) {
		core.English, dark, dpi, clientH = english, night, scale, height
		setTheme()
		resize(0x02ca0000)
		layout()
	}
	for i, icon := range append(trayIcons[:], appIcon) {
		if icon == 0 {
			t.Fatalf("icon %d missing from the resources", i)
		}
	}
	connected, online = true, true
	if tip := syscall.UTF16ToString(trayTip()); !strings.Contains(tip, "연결됨") {
		t.Fatalf("tray tip %q", tip)
	}
	online = false
	if nid := trayData(); nid.Icon != trayIcons[1] {
		t.Fatal("tray must show the gray icon while the hub is unreachable")
	}
	connected, online = false, true
	setLook(false, false, 96, clientMax)
	snap("pair-ko")
	mode("192.168.0.10", 2)
	updateDevices(devices)
	updateHistory(items)
	setStatus("samsung SM-S931N · " + core.T("받기 완료 · Ctrl+V로 붙여넣으세요."))
	snap("home-ko")
	// The slab must be the brand green, not an unpainted window.
	if r, g, b, _ := capture(t).At(int(s(36)), int(s(60))).RGBA(); r>>8 != 0 || g>>8 != 0x69 || b>>8 != 0x58 {
		t.Fatalf("slab color %x %x %x", r>>8, g>>8, b>>8)
	}
	setLook(true, true, 144, clientMin)
	updateHistory(items)
	setStatus("samsung SM-S931N · " + core.T("받기 완료 · Ctrl+V로 붙여넣으세요."))
	snap("home-en-dark-150")
	updateTransfer(&core.Transfer{Name: "아주 긴 이름의 여름 휴가 가족 사진 모음 원본.zip", Sending: true, Percent: 45, Waiting: 2})
	snap("sending-en-dark-150")
	updateTransfer(nil)
	updateVersion = "0.5.0"
	open(pageSettings)
	snap("settings-en-dark-150")
	setLook(false, false, 96, clientMax)
	autoStart = true
	refresh()
	snap("settings-ko")
	open(pageHome)
	updateTransfer(&core.Transfer{Name: "회의 자료.pdf", Percent: 80})
	snap("receiving-ko")
	updateTransfer(nil)
	online = false
	sending = false
	setStatus(core.T("허브에 연결할 수 없습니다. IP와 네트워크를 확인하세요"))
	updateHistory(nil)
	snap("lost-ko")
	online = true
	for _, night := range []bool{false, true} {
		setLook(night, night, 96, clientMax)
		name := map[bool]string{false: "tray-menu-ko", true: "tray-menu-en-dark"}[night]
		snapMenu(t, dir, name)
	}
	if shots != 8 {
		t.Fatal("missing screens")
	}
}

func trayTip() []uint16 { nid := trayData(); return nid.Tip[:] }

func save(t *testing.T, dir, name string, picture image.Image) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, picture); err != nil {
		t.Fatal(err)
	}
}

// snapMenu opens the real tray menu, photographs it from a timer and closes it.
func snapMenu(t *testing.T, dir, name string) {
	t.Helper()
	var picture image.Image
	user.NewProc("SetTimer").Call(window, 99, 500, syscall.NewCallback(func(hwnd, msg, id, now uintptr) uintptr {
		user.NewProc("KillTimer").Call(hwnd, id)
		class := str("#32768")
		if menu, _, _ := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), 0); menu != 0 {
			var r rect
			user.NewProc("GetWindowRect").Call(menu, uintptr(unsafe.Pointer(&r)))
			picture = grab(t, menu, int(r.R-r.L), int(r.B-r.T), 2)
		}
		runtime.KeepAlive(class)
		user.NewProc("EndMenu").Call()
		return 0
	}))
	showTrayMenu()
	if picture == nil {
		t.Fatal("tray menu did not open")
	}
	save(t, dir, name, picture)
}

func capture(t *testing.T) image.Image {
	t.Helper()
	return grab(t, window, int(s(clientW)), int(s(clientH)), 3) // CLIENTONLY | RENDERFULLCONTENT
}

func grab(t *testing.T, target uintptr, w, h int, flags uintptr) image.Image {
	t.Helper()
	screen, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, screen)
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(screen)
	defer gdi.NewProc("DeleteDC").Call(dc)
	bitmap, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(screen, uintptr(w), uintptr(h))
	defer gdi.NewProc("DeleteObject").Call(bitmap)
	gdi.NewProc("SelectObject").Call(dc, bitmap)
	if ok, _, _ := user.NewProc("PrintWindow").Call(target, dc, flags); ok == 0 {
		t.Fatal("PrintWindow")
	}
	head := struct {
		Size                   uint32
		Width, Height          int32
		Planes, Bits           uint16
		Compression, ImageSize uint32
		XPels, YPels           int32
		Used, Important        uint32
	}{Size: 40, Width: int32(w), Height: int32(-h), Planes: 1, Bits: 32}
	pixels := make([]byte, w*h*4)
	if n, _, _ := gdi.NewProc("GetDIBits").Call(dc, bitmap, 0, uintptr(h), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&head)), 0); n == 0 {
		t.Fatal("GetDIBits")
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(pixels); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = pixels[i+2], pixels[i+1], pixels[i], 255
	}
	return out
}
