package main

import (
	"clipbridge/core"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// A library planted beside the program must not load once the search path is limited.
func TestSystemLibrariesOnly(t *testing.T) {
	if os.Getenv("CLIPBRIDGE_PLANT") == "" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		real, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "version.dll"))
		if err != nil {
			t.Fatal(err)
		}
		plant := filepath.Join(filepath.Dir(exe), "clipbridge-plant.dll")
		if err := os.WriteFile(plant, real, 0600); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"open", "limited"} { // A fresh process each time
			c := exec.Command(exe, "-test.run", "TestSystemLibrariesOnly")
			c.Env = append(os.Environ(), "CLIPBRIDGE_PLANT="+mode)
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("%s: %s", mode, out)
			}
		}
		return
	}
	limited := os.Getenv("CLIPBRIDGE_PLANT") == "limited"
	if limited {
		systemLibrariesOnly()
	}
	if loaded := syscall.NewLazyDLL("clipbridge-plant.dll").Load() == nil; loaded == limited {
		t.Fatalf("limited=%v loaded=%v", limited, loaded)
	}
	if err := gdipCheck(); err != nil {
		t.Fatal(err)
	}
}

func gdipCheck() error {
	for _, name := range []string{"gdiplus.dll", "dwmapi.dll", "uxtheme.dll", "comdlg32.dll"} {
		if err := syscall.NewLazyDLL(name).Load(); err != nil {
			return err
		}
	}
	return nil
}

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

func TestPasswordMarksAreRespected(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("only write to a disposable hosted Windows clipboard")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window, _, _ = create.Call(0, uintptr(unsafe.Pointer(str("STATIC"))), 0, 0x80000000, 0, 0, 10, 10, 0, 0, 0, 0)
	defer user.NewProc("DestroyWindow").Call(window)
	for name, want := range map[string]bool{"": false, "Clipboard Viewer Ignore": true, "CanIncludeInClipboardHistory": true, "CanUploadToCloudClipboard": true} {
		if ok, _, _ := openBoard.Call(window); ok == 0 {
			t.Fatal("open clipboard")
		}
		user.NewProc("EmptyClipboard").Call()
		give(cfText, allocate([]uint16{'x', 0}))
		if name != "" {
			id, _, _ := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(str(name))))
			give(id, allocate([]uint16{0, 0}))
		}
		got := protectedByApp()
		closeBoard.Call()
		if got != want {
			t.Fatalf("%q: protected=%v", name, got)
		}
	}
}
