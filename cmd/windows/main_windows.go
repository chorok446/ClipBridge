//go:build windows

// A self-contained native client. All window and clipboard operations run on
// the same locked OS thread; network callbacks post messages to this thread.
package main

import (
	"clipbridge/core"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user       = syscall.NewLazyDLL("user32.dll")
	kernel     = syscall.NewLazyDLL("kernel32.dll")
	gdi        = syscall.NewLazyDLL("gdi32.dll")
	create     = user.NewProc("CreateWindowExW")
	send       = user.NewProc("SendMessageW")
	post       = user.NewProc("PostMessageW")
	setText    = user.NewProc("SetWindowTextW")
	show       = user.NewProc("ShowWindow")
	seq        = user.NewProc("GetClipboardSequenceNumber")
	openBoard  = user.NewProc("OpenClipboard")
	closeBoard = user.NewProc("CloseClipboard")
	getData    = user.NewProc("GetClipboardData")
	setData    = user.NewProc("SetClipboardData")
	available  = user.NewProc("IsClipboardFormatAvailable")
	lock       = kernel.NewProc("GlobalLock")
	unlock     = kernel.NewProc("GlobalUnlock")
	move       = kernel.NewProc("RtlMoveMemory")

	exclude                                       uintptr
	origin                                        uintptr
	previous                                      uintptr
	instance, window, font                        uintptr
	ip, code, pair, status, toggle                uintptr
	sendBtn, getBtn, forget, title, hint, details uintptr

	msg                         message
	sendAuto                    uintptr
	enabled, connected, sending bool
	client                      *core.Desktop
	events                      = make(chan core.Event, 64)
)

const (
	notify       = 0x8001
	wmCommand    = 0x111
	wmTimer      = 0x113
	wmSetFont    = 0x30
	wmDestroy    = 2
	cfText       = 13 // CF_UNICODETEXT
	childVisible = 0x50000000
	tabStop      = 0x10000
)

type class struct {
	Size, Style                         uint32
	Proc                                uintptr
	ClassExtra, WndExtra                int32
	Instance, Icon, Cursor, Brush, Menu uintptr
	Name                                *uint16
	SmallIcon                           uintptr
}

type message struct {
	Window         uintptr
	ID             uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

func str(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func label(w uintptr, s string) {
	p := str(s)
	setText.Call(w, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}
func field(w uintptr) string {
	var buf [128]uint16
	user.NewProc("GetWindowTextW").Call(w, uintptr(unsafe.Pointer(&buf[0])), 128)
	return syscall.UTF16ToString(buf[:])
}
func visible(w uintptr, b bool) {
	if b {
		show.Call(w, 5)
	} else {
		show.Call(w, 0)
	}
}
func control(kind, text string, style, x, y, w, h, id uintptr) uintptr {
	k, t := str(kind), str(text)
	ex := uintptr(0)
	if kind == "EDIT" {
		ex = 0x200
	}
	handle, _, _ := create.Call(ex, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(t)), childVisible|style, x, y, w, h, window, id, instance, 0)
	runtime.KeepAlive(k)
	runtime.KeepAlive(t)
	send.Call(handle, wmSetFont, font, 1)
	return handle
}
func controls() {
	title = control("STATIC", "Mac 허브에 연결", 0, 26, 22, 425, 28, 0)
	hint = control("STATIC", "허브 IP", 0, 26, 65, 110, 25, 0)
	ip = control("EDIT", "", tabStop|0x80, 140, 58, 316, 34, 0)
	details = control("STATIC", "연결 코드", 0, 26, 115, 110, 25, 0)
	code = control("EDIT", "", tabStop|0x80, 140, 108, 316, 34, 0)
	pair = control("BUTTON", "기기 연결", tabStop, 26, 167, 430, 42, 1)
	toggle = control("BUTTON", "자동 받기", tabStop|3, 26, 58, 175, 30, 2)
	sendAuto = control("BUTTON", "자동 보내기", tabStop|3, 246, 58, 205, 30, 6)
	sendBtn = control("BUTTON", "현재 복사본 보내기", tabStop, 26, 105, 210, 42, 3)
	getBtn = control("BUTTON", "최근 항목 받기", tabStop, 246, 105, 210, 42, 4)
	forget = control("BUTTON", "연결 삭제", tabStop, 26, 164, 130, 38, 5)
	status = control("STATIC", "Mac에서 기기 추가를 누르고 내부 IP와 코드를 입력하세요.", 0, 26, 236, 430, 58, 0)
	control("STATIC", "자동 보내기를 켜면 자동 받기도 켜집니다. 비밀번호나 인증번호를 복사할 때는 자동 보내기를 꺼 주세요.", 0, 26, 304, 430, 68, 0)
	mode("")
}
func mode(host string) {
	connected = host != ""
	enabled, sending = false, false
	send.Call(sendAuto, 0xf1, 0, 0)
	send.Call(toggle, 0xf1, 0, 0)
	for _, w := range []uintptr{ip, code, pair, hint, details} {
		visible(w, !connected)
	}
	for _, w := range []uintptr{toggle, sendAuto, sendBtn, getBtn, forget} {
		visible(w, connected)
	}
	label(code, "")
	if connected {
		label(title, "ClipBridge    /    "+host)
	} else {
		label(title, "Mac 허브에 연결")
	}
}

func readClipboard(automatic bool) {
	if ok, _, _ := openBoard.Call(window); ok == 0 {
		if !automatic {
			label(status, "클립보드 사용 중입니다. 다시 시도하세요.")
		}
		return
	}
	defer closeBoard.Call()
	previous, _, _ = seq.Call()
	for _, format := range []uintptr{origin, exclude, 15} {
		if found, _, _ := available.Call(format); found != 0 {
			if !automatic {
				label(status, "보호되었거나 이미 받은 항목입니다.")
			}
			return
		}
	}
	data, _, _ := getData.Call(cfText)
	if data == 0 {
		if !automatic {
			label(status, "일반 텍스트를 먼저 복사하세요.")
		}
		return
	}
	n, _, _ := kernel.NewProc("GlobalSize").Call(data)
	if n < 2 || n > 2*(core.MaxText+1)+64 {
		label(status, "텍스트 최대 크기는 64 KiB입니다.")
		return
	}
	p, _, _ := lock.Call(data)
	if p == 0 {
		return
	}
	words := make([]uint16, n/2)
	move.Call(uintptr(unsafe.Pointer(&words[0])), p, uintptr(len(words)*2))
	body := syscall.UTF16ToString(words)
	unlock.Call(data)
	if body != "" {
		client.Do(core.Command{Op: "put", Text: body, Auto: automatic})
	}
}
func allocate[T byte | uint16](words []T) uintptr {
	size := uintptr(len(words)) * unsafe.Sizeof(words[0])
	data, _, _ := kernel.NewProc("GlobalAlloc").Call(0x42, size)
	if data == 0 {
		return 0
	}
	p, _, _ := lock.Call(data)
	if p == 0 {
		kernel.NewProc("GlobalFree").Call(data)
		return 0
	}
	move.Call(p, uintptr(unsafe.Pointer(&words[0])), size)
	unlock.Call(data)
	return data
}
func give(format, h uintptr) bool {
	if h == 0 {
		return false
	}
	if ok, _, _ := setData.Call(format, h); ok == 0 {
		kernel.NewProc("GlobalFree").Call(h)
		return false
	}
	return true
}
func apply(e core.Event, automatic bool) {
	if automatic && !enabled {
		return
	}
	var pixels []byte
	var png bool
	var words []uint16
	format := uintptr(cfText)
	if len(e.Image) > 0 {
		var err error
		pixels, png, err = dib(e.Image)
		if err != nil {
			label(status, "이미지를 열 수 없습니다.")
			return
		}
		format = 8 // CF_DIB
	} else {
		var err error
		words, err = syscall.UTF16FromString(e.Value)
		if err != nil || e.Value == "" {
			return
		}
	}
	if ok, _, _ := openBoard.Call(window); ok == 0 {
		label(status, "클립보드 사용 중 · 최근 항목 받기를 눌러 주세요.")
		return
	}
	defer closeBoard.Call()
	current, _, _ := seq.Call()
	if automatic && sending && current != previous {
		return
	}
	var h uintptr
	if pixels != nil {
		h = allocate(pixels)
	} else {
		h = allocate(words)
	}
	if h == 0 {
		return
	}
	if ok, _, _ := user.NewProc("EmptyClipboard").Call(); ok == 0 {
		kernel.NewProc("GlobalFree").Call(h)
		return
	}
	give(origin, allocate([]uint16{1, 0}))
	give(exclude, allocate([]uint16{1, 0}))
	if png {
		f, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(str("PNG"))))
		if f != 0 {
			give(f, allocate(e.Image))
		}
	}
	if give(format, h) {
		label(status, "받기 완료 · Ctrl+V로 붙여넣으세요.")
	} else {
		label(status, "클립보드 쓰기 실패")
	}
	previous, _, _ = seq.Call()
}
func handler(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case notify:
		var e core.Event
		select {
		case e = <-events:
		default:
			return 0
		}
		switch e.Kind {
		case "mode":
			mode(e.Host)
		case "status":
			label(status, e.Value)
		case "clip", "autoClip":
			apply(e, e.Kind == "autoClip")
		}
	case wmCommand:
		if w>>16 != 0 {
			return 0
		}
		switch w & 0xffff {
		case 1:
			client.Do(core.Command{Op: "pair", Host: field(ip), Code: field(code)})
		case 2, 6:
			check, _, _ := send.Call(toggle, 0xf0, 0, 0)
			wasEnabled := enabled
			enabled = connected && check == 1
			if w&0xffff == 6 {
				outgoing, _, _ := send.Call(sendAuto, 0xf0, 0, 0)
				sending = connected && outgoing == 1
				if sending && !enabled {
					enabled = true
					send.Call(toggle, 0xf1, 1, 0)
				}
			} else if !enabled {
				sending = false
				send.Call(sendAuto, 0xf1, 0, 0)
			}
			previous, _, _ = seq.Call()
			if enabled != wasEnabled {
				client.Do(core.Command{Op: "auto", Auto: enabled})
			}
		case 3:
			readClipboard(false)
		case 4:
			client.Do(core.Command{Op: "get"})
		case 5:
			enabled = false
			client.Do(core.Command{Op: "reset"})
		}
	case wmTimer:
		if enabled && sending {
			if now, _, _ := seq.Call(); now != previous {
				readClipboard(true)
			}
		}
	case wmDestroy:
		user.NewProc("PostQuitMessage").Call(0)
	default:
		r, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return r
	}
	return 0
}
func main() {
	runtime.LockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	name := str("ClipBridge.Native.Window")
	classInfo := class{Proc: syscall.NewCallback(handler), Instance: instance, Cursor: cursor, Brush: 16, Name: name}
	classInfo.Size = uint32(unsafe.Sizeof(classInfo))
	if ok, _, _ := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&classInfo))); ok == 0 {
		return
	}
	window, _, _ = create.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(str("ClipBridge"))), 0x00ca0000, 0x80000000, 0x80000000, 500, 430, 0, 0, instance, 0)
	if window == 0 {
		return
	}
	font, _, _ = gdi.NewProc("CreateFontW").Call(18, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(str("Malgun Gothic"))))
	register := user.NewProc("RegisterClipboardFormatW")
	origin, _, _ = register.Call(uintptr(unsafe.Pointer(str("ClipBridge.Origin"))))
	exclude, _, _ = register.Call(uintptr(unsafe.Pointer(str("ExcludeClipboardContentFromMonitorProcessing"))))
	controls()
	client = core.NewDesktop(func(e core.Event) { events <- e; post.Call(window, notify, 0, 0) })
	client.Do(core.Command{Op: "init"})
	user.NewProc("SetTimer").Call(window, 1, 450, 0)
	show.Call(window, 1)
	msgPointer := uintptr(unsafe.Pointer(&msg))
	for {
		n, _, _ := user.NewProc("GetMessageW").Call(msgPointer, 0, 0, 0)
		if int32(n) <= 0 {
			break
		}
		if handled, _, _ := user.NewProc("IsDialogMessageW").Call(window, msgPointer); handled == 0 {
			user.NewProc("TranslateMessage").Call(msgPointer)
			user.NewProc("DispatchMessageW").Call(msgPointer)
		}
	}

}
