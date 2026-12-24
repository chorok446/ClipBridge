//go:build windows

// A self-contained native client. All window and clipboard operations run on
// the same locked OS thread; network callbacks post messages to this thread.
package main

import (
	"clipbridge/core"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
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

	exclude                                       uintptr
	origin                                        uintptr
	previous                                      uintptr
	instance, window, font, appIcon               uintptr
	ip, code, pair, status, toggle                uintptr
	sendBtn, getBtn, forget, title, hint, details uintptr
	sendAuto, autoStart, quitBtn                  uintptr
	histLabel, histRefreshBtn, histClearBtn       uintptr
	historyBox, histCopyBtn                       uintptr
	targetLabel, targetCombo, openLinkBtn         uintptr
	fileBtn, folderBtn, updateBtn                 uintptr
	updateVersion                                 string
	historyItems                                  []core.HistoryItem
	deviceItems                                   []core.DeviceInfo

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
	childVisible    = 0x50000000
	tabStop         = 0x10000

	nimAdd     = 0
	nimModify  = 1
	nimDelete  = 2
	nifMessage = 1
	nifIcon    = 2
	nifTip     = 4
	nifInfo    = 16

	cmdOpen      = 101
	cmdQuit      = 102
	idHistReload = 10
	idHistClear  = 11
	idHistoryBox = 12
	idHistCopy   = 13
	idOpenLink   = 14
	idTargetBox  = 15
	idSendFile   = 16
	idOpenFolder = 17
	idUpdate     = 18

	lbAddString    = 0x0180
	lbResetContent = 0x0184
	lbGetCurSel    = 0x0188
	lbnDblClk      = 2

	cbAddString    = 0x0143
	cbGetCurSel    = 0x0147
	cbResetContent = 0x014B
	cbSetCurSel    = 0x014E

	hkcu      = uintptr(0x80000001)
	runSubkey = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName   = "ClipBridge"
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

func setupTray() {
	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd = window
	nid.ID = 1
	nid.Flags = nifMessage | nifIcon | nifTip
	nid.CallbackMessage = wmTray
	nid.Icon = appIcon
	tip, _ := syscall.UTF16FromString("ClipBridge")
	copy(nid.Tip[:], tip)
	ok, _, _ := notifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	trayReady = ok != 0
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
	label(updateBtn, "새 버전 "+version+" 설치")
	label(status, "새 버전 "+version+"을 설치할 수 있습니다.")
	if !trayReady {
		return
	}
	var nid notifyIconData
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd, nid.ID, nid.Flags = window, 1, nifInfo
	copy(nid.InfoTitle[:63], syscall.StringToUTF16("ClipBridge "+version))
	copy(nid.Info[:255], syscall.StringToUTF16("창을 열어 새 버전을 설치하세요."))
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
		label(status, "업데이트를 설치했습니다. 앱을 다시 실행하세요.")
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
	addItem := func(id uintptr, text string) {
		t := str(text)
		appendMenu.Call(menu, 0, id, uintptr(unsafe.Pointer(t)))
		runtime.KeepAlive(t)
	}
	addItem(cmdOpen, "ClipBridge 열기")
	if connected {
		appendMenu.Call(menu, 0x0800, 0, 0) // MF_SEPARATOR
		addItem(3, "현재 복사본 보내기")
		addItem(4, "최근 항목 받기")
		addItem(idSendFile, "파일 보내기…")
		addItem(idOpenFolder, "받은 파일 폴더 열기")
	}
	appendMenu.Call(menu, 0x0800, 0, 0)
	if updateVersion != "" {
		addItem(idUpdate, "새 버전 "+updateVersion+" 설치")
	} else {
		addItem(idUpdate, "업데이트 확인")
	}
	addItem(cmdQuit, "종료")
	foreground.Call(window)
	trackMenu.Call(menu, 0x0002, uintptr(pt.X), uintptr(pt.Y), 0, window, 0)
	post.Call(window, 0, 0, 0)
}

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
	if kind == "EDIT" || kind == "LISTBOX" {
		ex = 0x200
	}
	handle, _, _ := create.Call(ex, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(t)), childVisible|style, x, y, w, h, window, id, instance, 0)
	runtime.KeepAlive(k)
	runtime.KeepAlive(t)
	send.Call(handle, wmSetFont, font, 1)
	return handle
}
func controls() {
	title = control("STATIC", "Mac 허브에 연결", 0, 26, 16, 430, 28, 0)
	hint = control("STATIC", "허브 IP", 0, 26, 62, 110, 25, 0)
	ip = control("EDIT", "", tabStop|0x80, 140, 55, 316, 34, 0)
	details = control("STATIC", "연결 코드", 0, 26, 110, 110, 25, 0)
	code = control("EDIT", "", tabStop|0x80, 140, 103, 316, 34, 0)
	pair = control("BUTTON", "기기 연결", tabStop, 26, 158, 430, 40, 1)
	toggle = control("BUTTON", "자동 받기", tabStop|3, 26, 50, 195, 28, 2)
	sendAuto = control("BUTTON", "자동 보내기", tabStop|3, 246, 50, 210, 28, 6)
	sendBtn = control("BUTTON", "복사본 보내기", tabStop, 26, 88, 138, 36, 3)
	getBtn = control("BUTTON", "최근 항목 받기", tabStop, 172, 88, 138, 36, 4)
	openLinkBtn = control("BUTTON", "링크 열기", tabStop, 318, 88, 138, 36, idOpenLink)
	targetLabel = control("STATIC", "전송 대상", 0, 26, 136, 80, 24, 0)
	targetCombo = control("COMBOBOX", "", tabStop|0x00200000|0x0003, 112, 132, 344, 220, idTargetBox)
	fileBtn = control("BUTTON", "파일 보내기…", tabStop, 26, 168, 211, 34, idSendFile)
	folderBtn = control("BUTTON", "받은 파일 폴더", tabStop, 245, 168, 211, 34, idOpenFolder)
	histLabel = control("STATIC", "최근 공유 기록 (더블클릭 시 받기)", 0, 26, 216, 260, 24, 0)
	histRefreshBtn = control("BUTTON", "새로고침", tabStop, 294, 212, 80, 28, idHistReload)
	histClearBtn = control("BUTTON", "비우기", tabStop, 380, 212, 76, 28, idHistClear)
	historyBox = control("LISTBOX", "", tabStop|0x00200000|0x0001, 26, 246, 430, 124, idHistoryBox)
	histCopyBtn = control("BUTTON", "선택 기록 받기", tabStop, 26, 378, 148, 34, idHistCopy)
	forget = control("BUTTON", "연결 삭제", tabStop, 186, 378, 125, 34, 5)
	quitBtn = control("BUTTON", "완전 종료", tabStop, 326, 378, 130, 34, cmdQuit)
	autoStart = control("BUTTON", "로그인 시 자동 실행", tabStop|3, 26, 422, 220, 26, 7)
	updateBtn = control("BUTTON", "업데이트 확인", tabStop, 256, 418, 200, 32, idUpdate)
	send.Call(autoStart, 0xf1, checkState(isAutoStartEnabled()), 0)
	status = control("STATIC", "Mac에서 기기 추가를 누르고 내부 IP와 코드를 입력하세요.", 0, 26, 456, 430, 48, 0)
	control("STATIC", "창에 파일을 끌어 놓아도 전송됩니다. 창을 닫아도 시스템 트레이에서 계속 실행되며 공유 설정은 유지됩니다.", 0, 26, 510, 430, 54, 0)
	updateDevices(nil)
	mode("", 0)
}
func selectedTarget() string {
	sel, _, _ := send.Call(targetCombo, cbGetCurSel, 0, 0)
	idx := int(int32(sel)) - 1
	if idx < 0 || idx >= len(deviceItems) {
		return ""
	}
	return deviceItems[idx].ID
}
func updateDevices(devs []core.DeviceInfo) {
	prev := selectedTarget()
	deviceItems = devs
	send.Call(targetCombo, cbResetContent, 0, 0)
	all := str("연결된 모든 기기")
	send.Call(targetCombo, cbAddString, 0, uintptr(unsafe.Pointer(all)))
	runtime.KeepAlive(all)
	selIdx := 0
	for i, d := range devs {
		item := str(d.Name)
		send.Call(targetCombo, cbAddString, 0, uintptr(unsafe.Pointer(item)))
		runtime.KeepAlive(item)
		if prev != "" && d.ID == prev {
			selIdx = i + 1
		}
	}
	send.Call(targetCombo, cbSetCurSel, uintptr(selIdx), 0)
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
		sel, _, _ := send.Call(historyBox, lbGetCurSel, 0, 0)
		idx := int(int32(sel))
		if idx >= 0 && idx < len(historyItems) && historyItems[idx].URL != "" {
			link = historyItems[idx].URL
		}
	}
	if link == "" {
		label(status, "먼저 http:// 또는 https:// 링크를 복사하거나 기록에서 선택하세요.")
		return
	}
	client.Do(core.Command{Op: "openLink", Text: link, Target: selectedTarget()})
}
func sendFile(path string) {
	client.Do(core.Command{Op: "putFile", Path: path, Target: selectedTarget()})
}
func chooseFile() {
	if !connected {
		return
	}
	buf := make([]uint16, 32768)
	dialog := openFileName{Owner: window, File: &buf[0], MaxFile: uint32(len(buf)), Title: str("보낼 파일 선택 (최대 100 MiB)")}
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
		label(status, "먼저 Mac 허브에 연결하세요.")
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
		label(status, "다운로드 폴더를 열 수 없습니다.")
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
		label(status, "원격 기기에서 보낸 링크를 브라우저에서 열었습니다.")
	}
}
func updateHistoryList(items []core.HistoryItem) {
	historyItems = items
	send.Call(historyBox, lbResetContent, 0, 0)
	for _, it := range items {
		prefix := "[글] "
		if it.Kind == "link" {
			prefix = "[링크] "
		} else if it.Kind == "image" {
			prefix = "[이미지] "
		} else if it.Kind == "file" {
			prefix = "[파일] "
		}
		stamp := time.Unix(it.At, 0).Local().Format("15:04")
		line := str(stamp + "  " + prefix + it.Preview)
		send.Call(historyBox, lbAddString, 0, uintptr(unsafe.Pointer(line)))
		runtime.KeepAlive(line)
	}
}
func copySelectedHistory() {
	sel, _, _ := send.Call(historyBox, lbGetCurSel, 0, 0)
	idx := int(int32(sel))
	if idx < 0 || idx >= len(historyItems) {
		label(status, "받을 기록 항목을 먼저 선택하세요.")
		return
	}
	op := "get"
	if historyItems[idx].Kind == "file" {
		op = "getFile"
	}
	client.Do(core.Command{Op: op, ItemID: historyItems[idx].ID})
}
func mode(host string, sharing int) {
	connected = host != ""
	previous, _, _ = seq.Call()
	enabled = connected && sharing >= 1
	sending = connected && sharing == 2
	send.Call(toggle, 0xf1, checkState(enabled), 0)
	send.Call(sendAuto, 0xf1, checkState(sending), 0)
	for _, w := range []uintptr{ip, code, pair, hint, details} {
		visible(w, !connected)
	}
	for _, w := range []uintptr{toggle, sendAuto, sendBtn, getBtn, openLinkBtn, targetLabel, targetCombo, fileBtn, folderBtn, forget, histLabel, histRefreshBtn, histClearBtn, historyBox, histCopyBtn} {
		visible(w, connected)
	}
	if !connected {
		updateHistoryList(nil)
		updateDevices(nil)
	}
	label(code, "")
	if connected {
		label(title, "ClipBridge    /    "+host)
	} else {
		label(title, "Mac 허브에 연결")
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
	if data != 0 {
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
		label(status, "텍스트 또는 이미지를 먼저 복사하세요.")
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
			mode(e.Host, e.Sharing)
		case "history":
			updateHistoryList(e.History)
			updateDevices(e.Devices)
		case "update":
			offerUpdate(e.Value)
		case "updateInstalled":
			relaunch(e.Value)
		case "openLink":
			openIncomingLink(e.Value)
		case "status":
			label(status, e.Value)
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
	case wmDropFiles:
		dropFiles(w)
	case wmClose:
		if !exiting && trayReady {
			visible(window, false)
			return 0
		}
		removeTray()
		destroyWin.Call(window)
	case wmCommand:
		notifyCode := w >> 16
		cmdID := w & 0xffff
		if cmdID == idHistoryBox && notifyCode == lbnDblClk {
			copySelectedHistory()
			return 0
		}
		if notifyCode != 0 {
			return 0
		}
		switch cmdID {
		case 1:
			client.Do(core.Command{Op: "pair", Host: field(ip), Code: field(code)})
		case 2, 6:
			check, _, _ := send.Call(toggle, 0xf0, 0, 0)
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
			sharing := 0
			if sending {
				sharing = 2
			} else if enabled {
				sharing = 1
			}
			client.Do(core.Command{Op: "auto", Auto: enabled, Sharing: sharing})
		case 3:
			readClipboard(false)
		case 4:
			client.Do(core.Command{Op: "get"})
		case 5:
			enabled, sending = false, false
			client.Do(core.Command{Op: "reset"})
		case 7:
			checked, _, _ := send.Call(autoStart, 0xf0, 0, 0)
			want := checked == 1
			if setAutoStart(want) {
				if want {
					label(status, "Windows 로그인 시 트레이에서 자동 실행됩니다.")
				} else {
					label(status, "로그인 시 자동 실행을 해제했습니다.")
				}
			} else {
				send.Call(autoStart, 0xf1, checkState(!want), 0)
				label(status, "자동 실행 레지스트리 설정을 변경하지 못했습니다.")
			}
		case idHistReload:
			client.Do(core.Command{Op: "history"})
		case idHistClear:
			client.Do(core.Command{Op: "clearHistory"})
		case idHistCopy:
			copySelectedHistory()
		case idOpenLink:
			sendRemoteOpenLink()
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
		if enabled && sending {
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
func main() {
	runtime.LockOSThread()
	go core.CleanUpdate()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	appIcon, _, _ = user.NewProc("LoadIconW").Call(0, 32512)
	name := str("ClipBridge.Native.Window")
	classInfo := class{Proc: syscall.NewCallback(handler), Instance: instance, Icon: appIcon, SmallIcon: appIcon, Cursor: cursor, Brush: 16, Name: name}
	classInfo.Size = uint32(unsafe.Sizeof(classInfo))
	if ok, _, _ := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&classInfo))); ok == 0 {
		return
	}
	window, _, _ = create.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(str("ClipBridge"))), 0x00ca0000, 0x80000000, 0x80000000, 500, 627, 0, 0, instance, 0)
	if window == 0 {
		return
	}
	font, _, _ = gdi.NewProc("CreateFontW").Call(18, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(str("Malgun Gothic"))))
	register := user.NewProc("RegisterClipboardFormatW")
	origin, _, _ = register.Call(uintptr(unsafe.Pointer(str("ClipBridge.Origin"))))
	exclude, _, _ = register.Call(uintptr(unsafe.Pointer(str("ExcludeClipboardContentFromMonitorProcessing"))))
	controls()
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
