//go:build windows

package winapi

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmDestroy      = 0x0002
	wmHotkey       = 0x0312
	wmLButtonUp    = 0x0202
	wmRButtonUp    = 0x0205
	wmApp          = 0x8000
	wmTrayCallback = wmApp + 1

	nimAdd     = 0
	nimDelete  = 2
	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4

	mfString    = 0x0
	mfChecked   = 0x8
	mfSeparator = 0x800

	tpmRightButton = 0x2
	tpmReturnCmd   = 0x100

	ModAlt      = 0x1
	ModControl  = 0x2
	ModShift    = 0x4
	ModNoRepeat = 0x4000

	hotkeyToggle = 1

	cmdToggle = 1
	cmdPin    = 2
	cmdExit   = 3
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type msgT struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}

// TrayOptions configures the tray icon and the global show/hide hotkey. All
// callbacks run on the tray thread; marshal to the UI thread yourself.
type TrayOptions struct {
	Tooltip     string
	Icon        uintptr
	HotkeyMods  uint32
	HotkeyKey   uint32
	HotkeyName  string // shown in the menu, e.g. "Ctrl+Alt+T"
	OnHotkey    func() // global hotkey pressed
	OnToggle    func() // tray left-click / menu "show/hide"
	OnTogglePin func()
	IsPinned    func() bool
	OnExit      func()
}

// Tray owns a hidden window on a dedicated OS thread (go-webview2's message loop
// drops thread messages, so hotkeys and tray callbacks need their own loop).
type Tray struct {
	opts           TrayOptions
	hwnd           uintptr
	taskbarCreated uint32
	// HotkeyErr is non-nil when the global hotkey could not be registered
	// (usually because another program already owns it).
	HotkeyErr error
}

var activeTray *Tray

// StartTray creates the tray icon and registers the hotkey. It returns once the
// tray thread is initialised.
func StartTray(opts TrayOptions) (*Tray, error) {
	t := &Tray{opts: opts}
	ready := make(chan error, 1)
	go t.loop(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return t, nil
}

// Close removes the tray icon and stops the tray thread. It blocks until the icon
// is gone so no ghost icon is left behind when the process exits.
func (t *Tray) Close() {
	if t != nil && t.hwnd != 0 {
		procSendMessageW.Call(t.hwnd, wmClose, 0, 0)
	}
}

func (t *Tray) loop(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	activeTray = t
	var hinst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &hinst)

	className, _ := syscall.UTF16PtrFromString("IndexTranslateTrayWnd")
	wc := wndClassEx{
		LpfnWndProc:   windows.NewCallback(trayWndProc),
		HInstance:     uintptr(hinst),
		LpszClassName: className,
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	// A hidden top-level window (not message-only) so TrackPopupMenu can take
	// the foreground and dismiss correctly.
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), 0, 0,
		0, 0, 0, 0, 0, 0, uintptr(hinst), 0)
	if hwnd == 0 {
		ready <- fmt.Errorf("create tray window: %w", err)
		return
	}
	t.hwnd = hwnd

	tbc, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tbc)))
	t.taskbarCreated = uint32(r)

	t.addIcon()
	if t.opts.HotkeyKey != 0 {
		if ok, _, err := procRegisterHotKey.Call(hwnd, hotkeyToggle,
			uintptr(t.opts.HotkeyMods|ModNoRepeat), uintptr(t.opts.HotkeyKey)); ok == 0 {
			t.HotkeyErr = fmt.Errorf("register hotkey %s: %w", t.opts.HotkeyName, err)
		}
	}
	ready <- nil

	var m msgT
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (t *Tray) iconData() *notifyIconData {
	nid := &notifyIconData{HWnd: t.hwnd, UID: 1}
	nid.CbSize = uint32(unsafe.Sizeof(*nid))
	return nid
}

func (t *Tray) addIcon() {
	nid := t.iconData()
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayCallback
	nid.HIcon = t.opts.Icon
	tip, _ := syscall.UTF16FromString(t.opts.Tooltip)
	copy(nid.SzTip[:len(nid.SzTip)-1], tip)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(nid)))
}

func (t *Tray) removeIcon() {
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(t.iconData())))
}

func (t *Tray) showMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	appendItem := func(flags uint32, id uintptr, text string) {
		p, _ := syscall.UTF16PtrFromString(text)
		procAppendMenuW.Call(menu, uintptr(flags), id, uintptr(unsafe.Pointer(p)))
	}
	toggleText := "显示 / 隐藏"
	if t.opts.HotkeyName != "" && t.HotkeyErr == nil {
		toggleText += "\t" + t.opts.HotkeyName
	}
	appendItem(mfString, cmdToggle, toggleText)
	pinFlags := uint32(mfString)
	if t.opts.IsPinned != nil && t.opts.IsPinned() {
		pinFlags |= mfChecked
	}
	appendItem(pinFlags, cmdPin, "窗口置顶")
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	appendItem(mfString, cmdExit, "退出")

	var pt struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(t.hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd,
		uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	procPostMessageW.Call(t.hwnd, wmNull, 0, 0)

	switch cmd {
	case cmdToggle:
		call(t.opts.OnToggle)
	case cmdPin:
		call(t.opts.OnTogglePin)
	case cmdExit:
		call(t.opts.OnExit)
	}
}

func call(f func()) {
	if f != nil {
		f()
	}
}

func trayWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	t := activeTray
	if t != nil {
		switch {
		case msg == wmHotkey && wp == hotkeyToggle:
			call(t.opts.OnHotkey)
			return 0
		case msg == wmTrayCallback:
			switch uint32(lp) & 0xFFFF {
			case wmLButtonUp:
				call(t.opts.OnToggle)
			case wmRButtonUp:
				t.showMenu()
			}
			return 0
		case t.taskbarCreated != 0 && uint32(msg) == t.taskbarCreated:
			t.addIcon() // Explorer restarted
			return 0
		case msg == wmClose:
			procUnregisterHotKey.Call(hwnd, hotkeyToggle)
			t.removeIcon()
			procDestroyWindow.Call(hwnd)
			return 0
		case msg == wmDestroy:
			procPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}
