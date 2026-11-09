//go:build windows

// Package winapi holds the small amount of raw Win32 glue the client needs on top
// of go-webview2: topmost/show/hide, close-to-tray subclassing, icons, DPI, and a
// tray icon + global hotkey running on its own message-loop thread.
package winapi

import (
	"encoding/binary"
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	procSetWindowPos                  = user32.NewProc("SetWindowPos")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procIsWindowVisible               = user32.NewProc("IsWindowVisible")
	procIsIconic                      = user32.NewProc("IsIconic")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	procBringWindowToTop              = user32.NewProc("BringWindowToTop")
	procSetWindowLongPtrW             = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW               = user32.NewProc("CallWindowProcW")
	procSendMessageW                  = user32.NewProc("SendMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procGetWindowRect                 = user32.NewProc("GetWindowRect")
	procCreateIconFromResourceEx      = user32.NewProc("CreateIconFromResourceEx")
	procMessageBoxW                   = user32.NewProc("MessageBoxW")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	procGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procRegisterHotKey                = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey              = user32.NewProc("UnregisterHotKey")
	procCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	procAppendMenuW                   = user32.NewProc("AppendMenuW")
	procTrackPopupMenu                = user32.NewProc("TrackPopupMenu")
	procDestroyMenu                   = user32.NewProc("DestroyMenu")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procRegisterWindowMessageW        = user32.NewProc("RegisterWindowMessageW")
	procShellNotifyIconW              = shell32.NewProc("Shell_NotifyIconW")
)

const (
	swHide    = 0
	swShow    = 5
	swRestore = 9

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010

	gwlpWndProc = ^uintptr(3) // -4

	wmClose         = 0x0010
	wmSetIcon       = 0x0080
	wmNull          = 0x0000
	wmExitMenuLoop  = 0x0212
	wmExitSizeMove  = 0x0232
	wmGetMinMaxInfo = 0x0024
	wmNCLButtonDown = 0x00A1
	htCaption       = 2

	mbIconError = 0x10
)

var (
	hwndTopMost   = ^uintptr(0) // -1
	hwndNoTopMost = ^uintptr(1) // -2
)

// Rect mirrors the Win32 RECT.
type Rect struct{ Left, Top, Right, Bottom int32 }

// SetTopMost pins or unpins the window above all non-topmost windows.
func SetTopMost(hwnd uintptr, on bool) {
	after := hwndNoTopMost
	if on {
		after = hwndTopMost
	}
	procSetWindowPos.Call(hwnd, after, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// IsVisible reports whether the window is shown (and not minimized).
func IsVisible(hwnd uintptr) bool {
	v, _, _ := procIsWindowVisible.Call(hwnd)
	ic, _, _ := procIsIconic.Call(hwnd)
	return v != 0 && ic == 0
}

// IsForeground reports whether the window currently has the foreground.
func IsForeground(hwnd uintptr) bool {
	fg, _, _ := procGetForegroundWindow.Call()
	return fg == hwnd
}

// Show restores and activates the window.
func Show(hwnd uintptr) {
	if ic, _, _ := procIsIconic.Call(hwnd); ic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	} else {
		procShowWindow.Call(hwnd, swShow)
	}
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
}

// Hide hides the window (it stays reachable from the tray / hotkey).
func Hide(hwnd uintptr) { procShowWindow.Call(hwnd, swHide) }

// WindowRect returns the outer window rectangle in physical pixels.
func WindowRect(hwnd uintptr) Rect {
	var r Rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r
}

// EnableDPIAwareness must run before any window is created so WebView2 renders
// crisply on scaled displays.
func EnableDPIAwareness() {
	const perMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	if procSetProcessDpiAwarenessContext.Find() == nil {
		if r, _, _ := procSetProcessDpiAwarenessContext.Call(perMonitorV2); r != 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}
}

// SystemDPI returns the system DPI (96 = 100%).
func SystemDPI() int {
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d != 0 {
			return int(d)
		}
	}
	return 96
}

// WindowDPI returns the DPI of the monitor hosting the window.
func WindowDPI(hwnd uintptr) int {
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(hwnd); d != 0 {
			return int(d)
		}
	}
	return SystemDPI()
}

// closeHook state: one subclassed window per process is all we need.
var (
	origWndProc uintptr
	onCloseHook func() bool
	onModalExit func()
	noMinSize   bool
	subclassCB  = windows.NewCallback(subclassProc)
)

func subclassProc(hwnd, msg, wp, lp uintptr) uintptr {
	if msg == wmClose && onCloseHook != nil && onCloseHook() {
		return 0
	}
	if msg == wmGetMinMaxInfo && noMinSize {
		// Skip go-webview2's min-size clamp so the compact logo can be tiny.
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
		return r
	}
	r, _, _ := procCallWindowProcW.Call(origWndProc, hwnd, msg, wp, lp)
	if (msg == wmExitSizeMove || msg == wmExitMenuLoop) && onModalExit != nil {
		onModalExit()
	}
	return r
}

// OnModalLoopExit registers fn to run (on the UI thread) after a move/size or
// menu modal loop ends. Those loops drop thread messages, which is how
// webview.Dispatch wakes the UI thread, so fn should re-post a Dispatch.
func OnModalLoopExit(fn func()) { onModalExit = fn }

// InterceptClose subclasses hwnd so WM_CLOSE first calls fn; if fn returns true the
// close is swallowed (e.g. hide to tray instead of quitting).
func InterceptClose(hwnd uintptr, fn func() bool) {
	onCloseHook = fn
	origWndProc, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, subclassCB)
}

// Close posts WM_CLOSE to the window.
func Close(hwnd uintptr) { procPostMessageW.Call(hwnd, wmClose, 0, 0) }

// IconFromICO builds an HICON of roughly size x size pixels from .ico file bytes.
func IconFromICO(ico []byte, size int) (uintptr, error) {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return 0, errors.New("not an ico file")
	}
	count := int(binary.LittleEndian.Uint16(ico[4:]))
	best, bestDiff := -1, 1<<30
	for i := 0; i < count; i++ {
		e := 6 + i*16
		if e+16 > len(ico) {
			break
		}
		w := int(ico[e])
		if w == 0 {
			w = 256
		}
		diff := w - size
		if diff < 0 {
			diff = -diff * 2 // prefer downscaling a larger image
		}
		if diff < bestDiff {
			best, bestDiff = e, diff
		}
	}
	if best < 0 {
		return 0, errors.New("ico has no images")
	}
	n := binary.LittleEndian.Uint32(ico[best+8:])
	off := binary.LittleEndian.Uint32(ico[best+12:])
	if uint64(off)+uint64(n) > uint64(len(ico)) {
		return 0, errors.New("corrupt ico")
	}
	h, _, err := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&ico[off])), uintptr(n), 1, 0x00030000,
		uintptr(size), uintptr(size), 0)
	if h == 0 {
		return 0, err
	}
	return h, nil
}

// SetWindowIcon sets the title-bar / taskbar icons.
func SetWindowIcon(hwnd, big, small uintptr) {
	procSendMessageW.Call(hwnd, wmSetIcon, 1, big)
	procSendMessageW.Call(hwnd, wmSetIcon, 0, small)
}

// MessageBox shows a blocking error dialog.
func MessageBox(title, text string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), mbIconError)
}
