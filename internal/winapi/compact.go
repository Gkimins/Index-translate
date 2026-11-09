//go:build windows

package winapi

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Helpers for the compact (floating logo) mode: switching the frame style,
// positioning, a rounded window region and drag-to-move.

var (
	gdi32 = windows.NewLazySystemDLL("gdi32.dll")

	procGetWindowLongPtrW  = user32.NewProc("GetWindowLongPtrW")
	procSetWindowRgn       = user32.NewProc("SetWindowRgn")
	procMonitorFromRect    = user32.NewProc("MonitorFromRect")
	procGetMonitorInfoW    = user32.NewProc("GetMonitorInfoW")
	procReleaseCapture     = user32.NewProc("ReleaseCapture")
	procGetAsyncKeyState   = user32.NewProc("GetAsyncKeyState")
	procGetSystemMetrics   = user32.NewProc("GetSystemMetrics")
	procCreateRoundRectRgn = gdi32.NewProc("CreateRoundRectRgn")
)

const (
	gwlStyle   = ^uintptr(15) // -16
	gwlExStyle = ^uintptr(19) // -20

	WSPopup        = 0x80000000
	WSClipChildren = 0x02000000
	WSExToolWindow = 0x00000080
	WSExAppWindow  = 0x00040000

	swpNoZOrder     = 0x0004
	swpFrameChanged = 0x0020
	monitorNearest  = 2
	smSwapButton    = 23
)

type monitorInfo struct {
	CbSize  uint32
	Monitor Rect
	Work    Rect
	Flags   uint32
}

// Styles returns the window style and extended style.
func Styles(hwnd uintptr) (style, exStyle uintptr) {
	style, _, _ = procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	exStyle, _, _ = procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	return
}

// SetStyles replaces the window style and extended style.
func SetStyles(hwnd, style, exStyle uintptr) {
	procSetWindowLongPtrW.Call(hwnd, gwlStyle, style)
	procSetWindowLongPtrW.Call(hwnd, gwlExStyle, exStyle)
}

// SetBounds moves/resizes the window, applies pending style changes and sets the
// topmost state.
func SetBounds(hwnd uintptr, r Rect, topMost bool) {
	after := hwndNoTopMost
	if topMost {
		after = hwndTopMost
	}
	procSetWindowPos.Call(hwnd, after, uintptr(r.Left), uintptr(r.Top),
		uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpFrameChanged|swpNoActivate)
}

// SetRoundRegion clips the window to a rounded rectangle; radius 0 removes the clip.
func SetRoundRegion(hwnd uintptr, w, h, radius int32) {
	if radius == 0 {
		procSetWindowRgn.Call(hwnd, 0, 1)
		return
	}
	rgn, _, _ := procCreateRoundRectRgn.Call(0, 0, uintptr(w+1), uintptr(h+1), uintptr(radius), uintptr(radius))
	procSetWindowRgn.Call(hwnd, rgn, 1) // the system owns rgn afterwards
}

// WorkAreaFor returns the work area (screen bounds minus the taskbar) of the
// monitor nearest to r. Returns a zero Rect if no monitor could be resolved.
func WorkAreaFor(r Rect) Rect {
	mon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), monitorNearest)
	if mon == 0 {
		return Rect{}
	}
	mi := monitorInfo{}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return Rect{}
	}
	return mi.Work
}

// ClampToWorkArea moves r (keeping its size) fully inside the work area of the
// monitor nearest to it.
func ClampToWorkArea(r Rect) Rect {
	wa := WorkAreaFor(r)
	if wa == (Rect{}) {
		return r
	}
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if r.Left+w > wa.Right {
		r.Left = wa.Right - w
	}
	if r.Top+h > wa.Bottom {
		r.Top = wa.Bottom - h
	}
	if r.Left < wa.Left {
		r.Left = wa.Left
	}
	if r.Top < wa.Top {
		r.Top = wa.Top
	}
	r.Right, r.Bottom = r.Left+w, r.Top+h
	return r
}

// AllowTinySize disables the webview's minimum window size while on is true.
func AllowTinySize(on bool) { noMinSize = on }

// StartDrag starts a native window move with the mouse button still held, as if
// the user had pressed on a title bar.
func StartDrag(hwnd uintptr) {
	procReleaseCapture.Call()
	procPostMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
}

// CursorPos returns the cursor position in physical screen pixels.
func CursorPos() (x, y int32) {
	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y
}

// PrimaryButtonDown reports whether the primary mouse button is physically held,
// honouring swapped buttons.
func PrimaryButtonDown() bool {
	vk := uintptr(0x01) // VK_LBUTTON
	if swapped, _, _ := procGetSystemMetrics.Call(smSwapButton); swapped != 0 {
		vk = 0x02 // VK_RBUTTON
	}
	s, _, _ := procGetAsyncKeyState.Call(vk)
	return s&0x8000 != 0
}
