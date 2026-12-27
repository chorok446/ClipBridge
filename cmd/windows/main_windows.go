//go:build windows

// A self-contained native client. All window and clipboard operations run on
// the same locked OS thread; network callbacks post messages to this thread.
package main

import (
	"clipbridge/core"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

var (
	user        = syscall.NewLazyDLL("user32.dll")
	kernel      = syscall.NewLazyDLL("kernel32.dll")
	gdi         = syscall.NewLazyDLL("gdi32.dll")
	shell       = syscall.NewLazyDLL("shell32.dll")
	advapi      = syscall.NewLazyDLL("advapi32.dll")
	create      = user.NewProc("CreateWindowExW")
	send        = user.NewProc("SendMessageW")
	post        = user.NewProc("PostMessageW")
	setText     = user.NewProc("SetWindowTextW")
	show        = user.NewProc("ShowWindow")
	foreground  = user.NewProc("SetForegroundWindow")
	destroyWin  = user.NewProc("DestroyWindow")
	cursorPos   = user.NewProc("GetCursorPos")
	createMenu  = user.NewProc("CreatePopupMenu")
	appendMenu  = user.NewProc("AppendMenuW")
	trackMenu   = user.NewProc("TrackPopupMenu")
	destroyMenu = user.NewProc("DestroyMenu")
	seq         = user.NewProc("GetClipboardSequenceNumber")
	openBoard   = user.NewProc("OpenClipboard")
	closeBoard  = user.NewProc("CloseClipboard")
	getData     = user.NewProc("GetClipboardData")
	setData     = user.NewProc("SetClipboardData")
	available   = user.NewProc("IsClipboardFormatAvailable")
	lock        = kernel.NewProc("GlobalLock")
	unlock      = kernel.NewProc("GlobalUnlock")
	move        = kernel.NewProc("RtlMoveMemory")
	notifyIcon  = shell.NewProc("Shell_NotifyIconW")
	shellExec   = shell.NewProc("ShellExecuteW")
	regOpen     = advapi.NewProc("RegOpenKeyExW")
	regCreate   = advapi.NewProc("RegCreateKeyExW")
	regSet      = advapi.NewProc("RegSetValueExW")
	regDelete   = advapi.NewProc("RegDeleteValueW")
	regQuery    = advapi.NewProc("RegQueryValueExW")
	regClose    = advapi.NewProc("RegCloseKey")
	acceptDrop  = shell.NewProc("DragAcceptFiles")
	queryDrop   = shell.NewProc("DragQueryFileW")
	finishDrop  = shell.NewProc("DragFinish")
	openDialog  = syscall.NewLazyDLL("comdlg32.dll").NewProc("GetOpenFileNameW")

	exclude                   uintptr
	origin                    uintptr
	previous                  uintptr
	instance, window, appIcon uintptr
	updateVersion             string
	trayIcons                 [2]uintptr // connected, not connected
	taskbarCreated            uint32

	msg                                             message
	enabled, connected, sending, trayReady, exiting bool
	client                                          *core.Desktop
	events                                          = make(chan core.Event, 64)
)

const (
	notify          = 0x8001
	wmTray          = 0x8002
	wmClose         = 0x0010
	wmCommand       = 0x111
	wmTimer         = 0x113
	wmSetFont       = 0x30
	wmDestroy       = 2
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmDropFiles     = 0x0233
	cfText          = 13 // CF_UNICODETEXT
	tabStop         = 0x10000

	nimAdd     = 0
	nimModify  = 1
	nimDelete  = 2
	nifMessage = 1
	nifIcon    = 2
	nifTip     = 4
	nifInfo    = 16

	cmdOpen       = 101
	cmdQuit       = 102
	cmdReceive    = 103
	cmdRemoteLink = 104

	hkcu      = uintptr(0x80000001)
	runSubkey = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName   = "ClipBridge"
	appSubkey = `Software\ClipBridge`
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

type point struct {
	X, Y int32
}

type notifyIconData struct {
	Size             uint32
	Wnd              uintptr
	ID               uint32
	Flags            uint32
	CallbackMessage  uint32
	Icon             uintptr
	Tip              [128]uint16
	State            uint32
	StateMask        uint32
	Info             [256]uint16
	VersionOrTimeout uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GuidItem         [16]byte
	BalloonIcon      uintptr
}

// OPENFILENAMEW. Field order and natural alignment match the 64-bit SDK layout.
type openFileName struct {
	Size                    uint32
	Owner, Instance         uintptr
	Filter, CustomFilter    *uint16
	MaxCustom, FilterIndex  uint32
	File                    *uint16
	MaxFile                 uint32
	FileTitle               *uint16
	MaxFileTitle            uint32
	InitialDir, Title       *uint16
	Flags                   uint32
	FileOffset, Extension   uint16
	DefaultExt              *uint16
	CustData, Hook, TplName uintptr
	Reserved                uintptr
	Reserved2, FlagsEx      uint32
}

func str(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func checkState(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

func isAutoStartEnabled() bool {
	var key uintptr
	sub := str(runSubkey)
	r, _, _ := regOpen.Call(hkcu, uintptr(unsafe.Pointer(sub)), 0, 0x20019, uintptr(unsafe.Pointer(&key)))
	runtime.KeepAlive(sub)
	if r != 0 {
		return false
	}
	defer regClose.Call(key)
	name := str(runName)
	var typ, size uint32
	q, _, _ := regQuery.Call(key, uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	runtime.KeepAlive(name)
	return q == 0 && size > 2
}

func setAutoStart(enable bool) bool {
	var key uintptr
	sub := str(runSubkey)
	r, _, _ := regCreate.Call(hkcu, uintptr(unsafe.Pointer(sub)), 0, 0, 0, 0x20006, 0, uintptr(unsafe.Pointer(&key)), 0)
	runtime.KeepAlive(sub)
	if r != 0 {
		return false
	}
	defer regClose.Call(key)
	name := str(runName)
	defer runtime.KeepAlive(name)
	if !enable {
		d, _, _ := regDelete.Call(key, uintptr(unsafe.Pointer(name)))
		return d == 0 || d == 2
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	val, err := syscall.UTF16FromString(`"` + exe + `" --tray`)
	if err != nil {
		return false
	}
	s, _, _ := regSet.Call(key, uintptr(unsafe.Pointer(name)), 0, 1, uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
	runtime.KeepAlive(val)
	return s == 0
}

func readDword(subkey, name string, missing uint32) uint32 {
	var key uintptr
	sub, value := str(subkey), str(name)
	defer runtime.KeepAlive(sub)
	defer runtime.KeepAlive(value)
	if r, _, _ := regOpen.Call(hkcu, uintptr(unsafe.Pointer(sub)), 0, 0x20019, uintptr(unsafe.Pointer(&key))); r != 0 {
		return missing
	}
	defer regClose.Call(key)
	var kind, data uint32
	size := uint32(4)
	if q, _, _ := regQuery.Call(key, uintptr(unsafe.Pointer(value)), 0, uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&size))); q != 0 || kind != 4 {
		return missing
	}
	return data
}

func writeDword(subkey, name string, data uint32) bool {
	var key uintptr
	sub, value := str(subkey), str(name)
	defer runtime.KeepAlive(sub)
	defer runtime.KeepAlive(value)
	if r, _, _ := regCreate.Call(hkcu, uintptr(unsafe.Pointer(sub)), 0, 0, 0, 0x20006, 0, uintptr(unsafe.Pointer(&key)), 0); r != 0 {
		return false
	}
	defer regClose.Call(key)
	w, _, _ := regSet.Call(key, uintptr(unsafe.Pointer(value)), 0, 4, uintptr(unsafe.Pointer(&data)), 4)
	return w == 0
}

// trayData describes the icon for the current state: gray while the hub is unreachable.
func trayData() notifyIconData {
	nid := notifyIconData{Wnd: window, ID: 1, Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTray}
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Icon = trayIcons[0]
	state := core.T("연결되지 않음")
	if connected && online {
		state = fmt.Sprintf(core.T("%s에 연결됨"), hubTitle()) + "\n" + sharingSummary()
	} else {
		nid.Icon = trayIcons[1]
		if connected {
			state = core.T("허브에 연결할 수 없습니다")
		}
	}
	copy(nid.Tip[:127], syscall.StringToUTF16("ClipBridge\n"+state))
	return nid
}

func sharingSummary() string {
	return core.T([]string{"자동 공유 꺼짐", "자동 받기 켜짐", "자동 보내기와 받기 켜짐", "자동 보내기 켜짐"}[sharingMode()])
}

func setupTray() {
	nid := trayData()
	ok, _, _ := notifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	trayReady = ok != 0
}

func updateTray() {
	if trayReady {
		nid := trayData()
		notifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
	}
}

func removeTray() {
	if !trayReady {
		return
	}
	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd = window
	nid.ID = 1
	notifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	trayReady = false
}

func offerUpdate(version string) {
	if updateVersion == version {
		return
	}
	updateVersion = version
	setStatus(fmt.Sprintf(core.T("새 버전 %s 설치 가능"), version))
	refresh()
	if !trayReady {
		return
	}
	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd, nid.ID, nid.Flags = window, 1, nifInfo
	copy(nid.InfoTitle[:63], syscall.StringToUTF16("ClipBridge "+version))
	copy(nid.Info[:255], syscall.StringToUTF16(core.T("설정에서 새 버전을 설치하세요.")))
	notifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}
func requestUpdate() {
	op := "checkUpdate"
	if updateVersion != "" {
		op = "installUpdate"
	}
	client.Do(core.Command{Op: op})
}
func relaunch(exe string) {
	var args []string
	if shown, _, _ := user.NewProc("IsWindowVisible").Call(window); shown == 0 {
		args = append(args, "--tray")
	}
	if exec.Command(exe, args...).Start() != nil {
		setStatus(core.T("업데이트를 설치했습니다. 앱을 다시 실행하세요."))
		return
	}
	exiting = true
	removeTray()
	destroyWin.Call(window)
}

func restoreWindow() {
	show.Call(window, 9) // SW_RESTORE
	show.Call(window, 5) // SW_SHOW
	foreground.Call(window)
}

func showTrayMenu() {
	var pt point
	cursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	menu, _, _ := createMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	add := func(id, flags uintptr, text string) {
		t := str(text)
		appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(t)))
		runtime.KeepAlive(t)
	}
	separator := func() { appendMenu.Call(menu, 0x0800, 0, 0) }
	add(cmdOpen, 0, core.T("ClipBridge 열기"))
	user.NewProc("SetMenuDefaultItem").Call(menu, cmdOpen, 0)
	if connected {
		separator()
		add(idAutoSend, 8*checkState(sending), core.T("자동 보내기")) // MF_CHECKED
		add(idReceive, 8*checkState(enabled), core.T("자동 받기"))
		separator()
		add(idSend, 0, core.T("복사본 보내기"))
		add(cmdReceive, 0, core.T("최근 항목 받기"))
		add(cmdRemoteLink, 0, core.T("복사한 링크를 다른 기기에서 열기"))
		add(idSendFile, 0, core.T("파일 보내기"))
		add(idOpenFolder, 0, core.T("받은 파일 폴더 열기"))
	}
	separator()
	if updateVersion != "" {
		add(idUpdate, 0, fmt.Sprintf(core.T("새 버전 %s 설치"), updateVersion))
	} else {
		add(idUpdate, 0, core.T("업데이트 확인"))
	}
	add(cmdQuit, 0, core.T("앱 종료"))
	foreground.Call(window)
	trackMenu.Call(menu, 0x0022, uintptr(pt.X), uintptr(pt.Y), 0, window, 0) // RIGHTBUTTON | BOTTOMALIGN
	post.Call(window, 0, 0, 0)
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
func readPlainClipboardText() string {
	if ok, _, _ := openBoard.Call(window); ok == 0 {
		return ""
	}
	defer closeBoard.Call()
	data, _, _ := getData.Call(cfText)
	if data == 0 {
		return ""
	}
	n, _, _ := kernel.NewProc("GlobalSize").Call(data)
	if n < 2 || n > 2*(core.MaxText+1)+64 {
		return ""
	}
	p, _, _ := lock.Call(data)
	if p == 0 {
		return ""
	}
	defer unlock.Call(data)
	words := make([]uint16, n/2)
	move.Call(uintptr(unsafe.Pointer(&words[0])), p, uintptr(len(words)*2))
	return syscall.UTF16ToString(words)
}
func sendRemoteOpenLink() {
	link := core.ExtractHTTPURL(readPlainClipboardText())
	if link == "" {
		setStatus(core.T("먼저 http:// 또는 https:// 링크를 복사하세요."))
		return
	}
	client.Do(core.Command{Op: "openLink", Text: link, Target: targetID})
}
func sendFile(path string) {
	client.Do(core.Command{Op: "putFile", Path: path, Target: targetID})
}
func chooseFile() {
	if !connected {
		return
	}
	buf := make([]uint16, 32768)
	dialog := openFileName{Owner: window, File: &buf[0], MaxFile: uint32(len(buf)), Title: str(core.T("보낼 파일 선택 (최대 100 MiB)"))}
	dialog.Size = uint32(unsafe.Sizeof(dialog))
	dialog.Flags = 0x00081808 // EXPLORER | FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR
	if ok, _, _ := openDialog.Call(uintptr(unsafe.Pointer(&dialog))); ok != 0 {
		sendFile(syscall.UTF16ToString(buf))
	}
	runtime.KeepAlive(buf)
}
func dropFiles(drop uintptr) {
	defer finishDrop.Call(drop)
	if !connected {
		setStatus(core.T("먼저 Mac 허브에 연결하세요."))
		return
	}
	count, _, _ := queryDrop.Call(drop, 0xffffffff, 0, 0)
	for i := uintptr(0); i < count; i++ {
		n, _, _ := queryDrop.Call(drop, i, 0, 0)
		if n == 0 {
			continue
		}
		buf := make([]uint16, n+1)
		queryDrop.Call(drop, i, uintptr(unsafe.Pointer(&buf[0])), n+1)
		sendFile(syscall.UTF16ToString(buf))
	}
}
func openDownloads() {
	dir, err := core.DownloadsDir()
	if err != nil {
		setStatus(core.T("다운로드 폴더를 열 수 없습니다."))
		return
	}
	verb, target := str("open"), str(dir)
	shellExec.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	runtime.KeepAlive(verb)
	runtime.KeepAlive(target)
}
func openIncomingLink(raw string) {
	if !enabled {
		return
	}
	u := core.ExtractHTTPURL(raw)
	if u == "" || u != raw {
		return
	}
	verb := str("open")
	target := str(u)
	r, _, _ := shellExec.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	runtime.KeepAlive(verb)
	runtime.KeepAlive(target)
	if r > 32 {
		setStatus(core.T("원격 기기에서 보낸 링크를 브라우저에서 열었습니다."))
	}
}
func mode(host string, sharing int) {
	connected = host != ""
	hostIP = host
	previous, _, _ = seq.Call()
	enabled = connected && (sharing == 1 || sharing == 2)
	sending = connected && sharing >= 2
	if !connected {
		historyItems, deviceItems, targetID, hubName = nil, nil, "", ""
		setLabel(codeBox, "")
	} else if statusText == "" {
		statusText = core.T("허브 확인 중…")
	}
	refresh()
}

func sharingMode() int {
	switch {
	case enabled && sending:
		return 2
	case sending:
		return 3
	case enabled:
		return 1
	}
	return 0
}

func updateDevices(devices []core.DeviceInfo) {
	deviceItems = devices
	known := targetID == ""
	for _, d := range devices {
		if d.ID == "hub" {
			hubName = shortName(d.Name)
		}
		known = known || d.ID == targetID
	}
	if !known {
		targetID = ""
	}
}

func readBytesHandle(data uintptr, maxBytes uintptr) []byte {
	if data == 0 {
		return nil
	}
	n, _, _ := kernel.NewProc("GlobalSize").Call(data)
	if n == 0 || n > maxBytes {
		return nil
	}
	p, _, _ := lock.Call(data)
	if p == 0 {
		return nil
	}
	defer unlock.Call(data)
	buf := make([]byte, n)
	move.Call(uintptr(unsafe.Pointer(&buf[0])), p, n)
	return buf
}

// protectedByApp reports the marks that password managers and browsers put on secrets.
// The clipboard must be open.
func protectedByApp() bool {
	format := func(name string) uintptr {
		p := str(name)
		defer runtime.KeepAlive(p)
		id, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(p)))
		return id
	}
	if has, _, _ := available.Call(format("Clipboard Viewer Ignore")); has != 0 {
		return true
	}
	for _, name := range []string{"CanIncludeInClipboardHistory", "CanUploadToCloudClipboard"} {
		if h, _, _ := getData.Call(format(name)); h != 0 {
			if b := readBytesHandle(h, 64); len(b) >= 4 && b[0]|b[1]|b[2]|b[3] == 0 {
				return true
			}
		}
	}
	return false
}

func readClipboard(automatic bool) {
	if ok, _, _ := openBoard.Call(window); ok == 0 {
		if !automatic {
			setStatus(core.T("클립보드 사용 중입니다. 다시 시도하세요."))
		}
		return
	}
	defer closeBoard.Call()
	previous, _, _ = seq.Call()
	protected := protectedByApp()
	for _, format := range []uintptr{origin, exclude, 15} {
		if found, _, _ := available.Call(format); found != 0 {
			protected = true
		}
	}
	if protected {
		if !automatic {
			setStatus(core.T("보호되었거나 이미 받은 항목입니다."))
		}
		return
	}
	data, _, _ := getData.Call(cfText)
	if data != 0 {
		n, _, _ := kernel.NewProc("GlobalSize").Call(data)
		if n < 2 || n > 2*(core.MaxText+1)+64 {
			setStatus(core.T("텍스트 최대 크기는 64 KiB입니다."))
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
		return
	}
	pngFmt, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(str("PNG"))))
	if pngFmt != 0 {
		if hasPNG, _, _ := available.Call(pngFmt); hasPNG != 0 {
			if h, _, _ := getData.Call(pngFmt); h != 0 {
				if raw := readBytesHandle(h, 64<<20); raw != nil {
					if img, err := normalizeClipboardPNG(raw); err == nil {
						client.Do(core.Command{Op: "putImage", Image: img, Auto: automatic})
						return
					}
				}
			}
		}
	}
	if hasDIB, _, _ := available.Call(8); hasDIB != 0 {
		if h, _, _ := getData.Call(8); h != 0 {
			if raw := readBytesHandle(h, 128<<20); raw != nil {
				if img, err := encodeDIB(raw); err == nil {
					client.Do(core.Command{Op: "putImage", Image: img, Auto: automatic})
					return
				}
			}
		}
	}
	if !automatic {
		setStatus(core.T("텍스트 또는 이미지를 먼저 복사하세요."))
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
			setStatus(core.T("이미지를 열 수 없습니다."))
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
		setStatus(core.T("클립보드 사용 중 · 최근 항목 받기를 눌러 주세요."))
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
		done := core.T("받기 완료 · Ctrl+V로 붙여넣으세요.")
		if e.From != "" {
			done = shortName(e.From) + " · " + done
		}
		setStatus(done)
	} else {
		setStatus(core.T("클립보드 쓰기 실패"))
	}
	previous, _, _ = seq.Call()
}
func handler(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	if msg == taskbarCreated && msg != 0 { // Explorer restarted and forgot the icon.
		setupTray()
		return 0
	}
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
			mode(e.Host, e.Sharing)
		case "history":
			if e.Devices != nil { // Clearing the history says nothing about devices.
				updateDevices(e.Devices)
			}
			updateHistory(e.History)
		case "transfer":
			updateTransfer(e.Transfer)
		case "link":
			online = e.Value == "connected"
			if online {
				statusText = ""
			}
			refresh()
		case "update":
			offerUpdate(e.Value)
		case "updateInstalled":
			relaunch(e.Value)
		case "openLink":
			openIncomingLink(e.Value)
		case "status":
			setStatus(e.Value)
		case "clip", "autoClip":
			apply(e, e.Kind == "autoClip")
		}
	case wmTray:
		switch l & 0xffff {
		case wmLButtonUp, wmLButtonDblClk:
			restoreWindow()
		case wmRButtonUp:
			showTrayMenu()
		}
	case 0x000f: // WM_PAINT
		var ps [72]byte
		dc, _, _ := user.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintWindow(dc)
		user.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0024: // WM_GETMINMAXINFO: the default limit is the screen size.
		(*[10]int32)(pointer(l))[9] = 10000
	case 0x002b: // WM_DRAWITEM
		drawControl((*drawItem)(pointer(l)))
		return 1
	case 0x0133, 0x0134: // WM_CTLCOLOREDIT, WM_CTLCOLORLISTBOX
		if msg == 0x0134 {
			return bgBrush
		}
		gdi.NewProc("SetTextColor").Call(w, colorref(theme.ink))
		gdi.NewProc("SetBkColor").Call(w, colorref(theme.soft))
		return boxBrush
	case 0x001a: // WM_SETTINGCHANGE
		applyTheme()
		refresh()
	case 0x02e0: // WM_DPICHANGED
		dpi = int(w & 0xffff)
		loadTrayIcons()
		area := *(*rect)(pointer(l))
		user.NewProc("SetWindowPos").Call(hwnd, 0, uintptr(area.L), uintptr(area.T), uintptr(area.R-area.L), uintptr(area.B-area.T), 0x0014)
		fitScreen()
		resize(0x02ca0000)
		layout()
	case wmDropFiles:
		dropFiles(w)
	case wmClose:
		if !exiting && trayReady && keepOpen {
			visible(window, false)
			return 0
		}
		removeTray()
		destroyWin.Call(window)
	case wmCommand:
		notifyCode := w >> 16
		cmdID := w & 0xffff
		if notifyCode != 0 && notifyCode != 5 { // BN_CLICKED, BN_DOUBLECLICKED
			return 0
		}
		switch cmdID {
		case idPair: // Also Enter, from any control.
			if focus, _, _ := user.NewProc("GetFocus").Call(); page == pageHome && focus == list {
				sel, _, _ := send.Call(list, 0x0188, 0, 0)
				activate(int(int32(sel)), false)
			} else if page == pagePair {
				client.Do(core.Command{Op: "pair", Host: field(ipBox), Code: field(codeBox)})
			}
		case idReceive, idAutoSend:
			if cmdID == idReceive {
				enabled = !enabled
			} else {
				sending = !sending
			}
			previous, _, _ = seq.Call()
			refresh()
			client.Do(core.Command{Op: "auto", Auto: enabled || sending, Sharing: sharingMode()})
		case idSend:
			readClipboard(false)
		case cmdReceive:
			client.Do(core.Command{Op: "get"})
		case cmdRemoteLink:
			sendRemoteOpenLink()
		case idForget:
			if confirm(core.T("허브 연결을 삭제할까요? 다시 사용하려면 새 연결 코드가 필요합니다.")) {
				enabled, sending = false, false
				client.Do(core.Command{Op: "reset"})
			}
		case idAutoStart:
			if setAutoStart(!autoStart) {
				autoStart = !autoStart
			} else {
				setStatus(core.T("자동 실행 설정을 변경하지 못했습니다."))
			}
			refresh()
		case idKeepOpen:
			if writeDword(appSubkey, "QuitOnClose", uint32(checkState(keepOpen))) {
				keepOpen = !keepOpen
			}
			refresh()
		case idHistClear:
			if confirm(core.T("최근 공유를 비울까요? 모든 기기의 공유 기록과 허브에 보관 중인 파일이 지워집니다.")) {
				client.Do(core.Command{Op: "clearHistory"})
			}
		case idStopFiles:
			client.Do(core.Command{Op: "cancelTransfers"})
		case idTargetBox:
			chooseTarget()
		case idSettings:
			open(pageSettings)
		case idBack, idCancel:
			if page == pageSettings {
				open(pageHome)
			}
		case idUpdate:
			requestUpdate()
		case idSendFile:
			chooseFile()
		case idOpenFolder:
			openDownloads()
		case cmdOpen:
			restoreWindow()
		case cmdQuit:
			exiting = true
			removeTray()
			destroyWin.Call(window)
		}
	case wmTimer:
		if sending {
			if now, _, _ := seq.Call(); now != previous {
				readClipboard(true)
			}
		}
	case wmDestroy:
		removeTray()
		user.NewProc("PostQuitMessage").Call(0)
	default:
		r, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return r
	}
	return 0
}

// pointer converts a message parameter that Windows guarantees to be an address.
func pointer(l uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&l)) }

func confirm(question string) bool {
	q, name := str(question), str("ClipBridge")
	answer, _, _ := user.NewProc("MessageBoxW").Call(window, uintptr(unsafe.Pointer(q)), uintptr(unsafe.Pointer(name)), 0x0131) // OKCANCEL | QUESTION | DEFBUTTON2
	runtime.KeepAlive(q)
	runtime.KeepAlive(name)
	return answer == 1
}

// systemLibrariesOnly stops Windows from loading a DLL that someone planted next to
// the app, for example in the Downloads folder. Call it before using other libraries.
func systemLibrariesOnly() {
	if set := kernel.NewProc("SetDefaultDllDirectories"); set.Find() == nil {
		set.Call(0x800) // LOAD_LIBRARY_SEARCH_SYSTEM32
	}
}

func main() {
	systemLibrariesOnly()
	runtime.LockOSThread()
	go core.CleanUpdate()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	startGraphics()
	autoStart = isAutoStartEnabled()
	keepOpen = readDword(appSubkey, "QuitOnClose", 0) == 0
	if !openWindow() {
		return
	}
	register := user.NewProc("RegisterClipboardFormatW")
	origin, _, _ = register.Call(uintptr(unsafe.Pointer(str("ClipBridge.Origin"))))
	exclude, _, _ = register.Call(uintptr(unsafe.Pointer(str("ExcludeClipboardContentFromMonitorProcessing"))))
	acceptDrop.Call(window, 1)
	setupTray()
	client = core.NewDesktop(func(e core.Event) { events <- e; post.Call(window, notify, 0, 0) })
	client.Do(core.Command{Op: "init"})
	user.NewProc("SetTimer").Call(window, 1, 450, 0)
	startInTray := false
	for _, arg := range os.Args[1:] {
		if arg == "--tray" {
			startInTray = true
		}
	}
	if !startInTray || !trayReady {
		show.Call(window, 1)
	}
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
