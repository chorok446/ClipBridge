package main

import (
	"clipbridge/core"
	"os"
	"runtime"
	"testing"
	"unsafe"
)

func TestHostedWindowsClipboard(t *testing.T) {
	if unsafe.Sizeof(notifyIconData{}) != 976 {
		t.Fatalf("unexpected NOTIFYICONDATAW size: %d", unsafe.Sizeof(notifyIconData{}))
	}
	if unsafe.Sizeof(openFileName{}) != 152 || unsafe.Offsetof(openFileName{}.Flags) != 96 {
		t.Fatalf("unexpected OPENFILENAMEW layout: %d", unsafe.Sizeof(openFileName{}))
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("only write to a disposable hosted Windows clipboard")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window, _, _ = create.Call(0, uintptr(unsafe.Pointer(str("STATIC"))), 0, 0x80000000, 0, 0, 10, 10, 0, 0, 0, 0)
	if window == 0 {
		t.Fatal("test window")
	}
	defer user.NewProc("DestroyWindow").Call(window)
	origin, _, _ = user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(str("ClipBridge.Origin"))))
	exclude, _, _ = user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(str("ExcludeClipboardContentFromMonitorProcessing"))))
	apply(core.Event{Image: testPNG()}, false)
	png, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(str("PNG"))))
	if ok, _, _ := openBoard.Call(window); ok == 0 {
		t.Fatal("open clipboard")
	}
	defer closeBoard.Call()
	for _, format := range []uintptr{8, png, origin} {
		if h, _, _ := getData.Call(format); h == 0 {
			t.Fatalf("missing clipboard format %d", format)
		}
	}
}
