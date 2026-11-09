//go:build windows

// Command bilibili-translate is a small Windows translator for the free public
// Index-Translate API (Index-Translate-35B-A3B), see call_api.py for the reference
// client.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	webview2 "github.com/jchv/go-webview2"

	"bilibili-translate/internal/config"
	"bilibili-translate/internal/translate"
	"bilibili-translate/internal/winapi"
)

//go:embed ui/index.html
var indexHTML string

//go:embed assets/icon.ico
var iconICO []byte

const (
	appTitle   = "Index Translate"
	hotkeyName = "Ctrl+Alt+T"
	hotkeyMods = winapi.ModControl | winapi.ModAlt
	hotkeyKey  = 'T'
	logoSize   = 52 // compact logo edge, DIPs
)

type app struct {
	w      webview2.WebView
	hwnd   uintptr
	client *translate.Client
	tray   *winapi.Tray
	notice string

	cfg      config.Config // UI thread only
	pinned   atomic.Bool
	quitting atomic.Bool
	compact  atomic.Bool
	pressing atomic.Bool // tracking a press on the compact logo

	// Full-window geometry saved while collapsed to the logo (UI thread only).
	fullRect          winapi.Rect
	fullStyle, fullEx uintptr

	mu     sync.Mutex
	cancel context.CancelFunc
}

// txEvent is pushed to window.onTx in the page.
type txEvent struct {
	ID   int    `json:"id"`
	Type string `json:"type"` // meta | delta | done | error
	Text string `json:"text"`
}

func main() {
	// WebView2 and its window must stay on the thread that created them.
	runtime.LockOSThread()
	winapi.EnableDPIAwareness()

	a := &app{cfg: config.Load()}
	a.client = translate.NewClient(a.cfg.APIBase, a.cfg.Model)
	a.pinned.Store(a.cfg.Pinned)

	scale := float64(winapi.SystemDPI()) / 96
	dataDir, _ := os.UserConfigDir()
	a.w = webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     os.Getenv("INDEX_TRANSLATE_DEBUG") != "",
		AutoFocus: true,
		DataPath:  filepath.Join(dataDir, "IndexTranslate", "WebView2"),
		WindowOptions: webview2.WindowOptions{
			Title:  appTitle,
			Width:  uint(float64(a.cfg.Width) * scale),
			Height: uint(float64(a.cfg.Height) * scale),
			Center: true,
		},
	})
	if a.w == nil {
		winapi.MessageBox(appTitle, "无法初始化 WebView2。\n请安装 Microsoft Edge WebView2 Runtime：\nhttps://developer.microsoft.com/microsoft-edge/webview2/")
		os.Exit(1)
	}
	defer a.w.Destroy()
	a.hwnd = uintptr(a.w.Window())
	a.w.SetSize(int(320*scale), int(300*scale), webview2.HintMin)

	a.setupIcons(scale)
	a.startTray(scale)
	winapi.InterceptClose(a.hwnd, a.onClose)
	// Dispatch posts a thread message that move/size/menu modal loops discard;
	// re-post afterwards so events queued during a window drag still drain.
	winapi.OnModalLoopExit(func() { a.w.Dispatch(func() {}) })
	if a.cfg.Pinned {
		winapi.SetTopMost(a.hwnd, true)
	}
	if a.cfg.Compact {
		a.setCompact(true)
	}

	a.bind()
	a.w.SetHtml(indexHTML)
	a.w.Run()

	a.cancelCurrent()
	a.tray.Close()
}

func (a *app) setupIcons(scale float64) {
	big, err1 := winapi.IconFromICO(iconICO, int(32*scale))
	small, err2 := winapi.IconFromICO(iconICO, int(16*scale))
	if err1 == nil && err2 == nil {
		winapi.SetWindowIcon(a.hwnd, big, small)
	}
}

func (a *app) startTray(scale float64) {
	icon, _ := winapi.IconFromICO(iconICO, int(16*scale))
	tray, err := winapi.StartTray(winapi.TrayOptions{
		Tooltip:    appTitle + "（" + hotkeyName + " 显示/隐藏）",
		Icon:       icon,
		HotkeyMods: hotkeyMods,
		HotkeyKey:  hotkeyKey,
		HotkeyName: hotkeyName,
		OnHotkey:   func() { a.toggle(true) },
		OnToggle:   func() { a.toggle(false) },
		OnTogglePin: func() {
			a.w.Dispatch(func() { a.setPin(!a.pinned.Load(), true) })
		},
		IsPinned: a.pinned.Load,
		OnExit:   func() { a.w.Dispatch(a.exit) },
	})
	if err != nil {
		a.notice = "托盘图标不可用，关闭窗口将直接退出"
		return
	}
	a.tray = tray
	if tray.HotkeyErr != nil {
		a.notice = "全局快捷键 " + hotkeyName + " 已被其他程序占用"
	}
}

// toggle runs on the tray thread. The hotkey hides only when the window is
// already in front (or expands the floating logo); tray clicks hide whenever it
// is visible.
func (a *app) toggle(fromHotkey bool) {
	visible := winapi.IsVisible(a.hwnd)
	if fromHotkey && visible && a.compact.Load() {
		a.w.Dispatch(func() { a.setCompact(false) })
		return
	}
	if visible && (!fromHotkey || winapi.IsForeground(a.hwnd)) {
		winapi.Hide(a.hwnd)
		return
	}
	winapi.Show(a.hwnd)
	a.w.Dispatch(func() { a.w.Eval("window.onShown && window.onShown()") })
}

// onClose hides to tray instead of quitting, unless exiting or no tray exists.
func (a *app) onClose() bool {
	if a.quitting.Load() || a.tray == nil {
		a.saveWindowSize()
		return false
	}
	winapi.Hide(a.hwnd)
	return true
}

func (a *app) exit() {
	a.quitting.Store(true)
	winapi.Close(a.hwnd)
}

func (a *app) saveWindowSize() {
	r := winapi.WindowRect(a.hwnd)
	if a.compact.Load() {
		a.cfg.LogoX, a.cfg.LogoY, a.cfg.LogoPlaced = int(r.Left), int(r.Top), true
		r = a.fullRect
	}
	scale := float64(winapi.WindowDPI(a.hwnd)) / 96
	if w, h := float64(r.Right-r.Left)/scale, float64(r.Bottom-r.Top)/scale; w > 0 && h > 0 {
		a.cfg.Width, a.cfg.Height = int(w), int(h)
	}
	_ = config.Save(a.cfg)
}

// setCompact switches between the full window and the floating logo. It must run
// on the UI thread.
func (a *app) setCompact(on bool) {
	if a.compact.Load() == on {
		return
	}
	scale := float64(winapi.WindowDPI(a.hwnd)) / 96
	if on {
		a.fullRect = winapi.WindowRect(a.hwnd)
		a.fullStyle, a.fullEx = winapi.Styles(a.hwnd)
		size := int32(logoSize * scale)
		r := winapi.Rect{Left: a.fullRect.Right - size - int32(24*scale), Top: a.fullRect.Top + int32(48*scale)}
		if a.cfg.LogoPlaced {
			r.Left, r.Top = int32(a.cfg.LogoX), int32(a.cfg.LogoY)
		}
		r.Right, r.Bottom = r.Left+size, r.Top+size
		r = winapi.ClampToWorkArea(r)

		a.compact.Store(true)
		a.w.Eval("window.onCompact && window.onCompact(true)")
		winapi.Hide(a.hwnd)
		winapi.AllowTinySize(true)
		winapi.SetStyles(a.hwnd, winapi.WSPopup|winapi.WSClipChildren,
			(a.fullEx|winapi.WSExToolWindow)&^winapi.WSExAppWindow)
		winapi.SetBounds(a.hwnd, r, true) // the logo always floats on top
		winapi.SetRoundRegion(a.hwnd, size, size, int32(14*scale))
		winapi.Show(a.hwnd)
		winapi.SetTopMost(a.hwnd, true) // z-order set while hidden does not stick
	} else {
		logo := winapi.WindowRect(a.hwnd)
		a.cfg.LogoX, a.cfg.LogoY, a.cfg.LogoPlaced = int(logo.Left), int(logo.Top), true
		// Grow from whichever corner the logo is actually nearest, so the window
		// expands "into" the screen instead of jumping to a hardcoded corner that
		// may be clipped (and reflowed elsewhere) once clamped to the work area.
		w, h := a.fullRect.Right-a.fullRect.Left, a.fullRect.Bottom-a.fullRect.Top
		left, top := logo.Left, logo.Top
		if wa := winapi.WorkAreaFor(logo); wa != (winapi.Rect{}) {
			if cx := (logo.Left + logo.Right) / 2; cx > (wa.Left+wa.Right)/2 {
				left = logo.Right - w
			}
			if cy := (logo.Top + logo.Bottom) / 2; cy > (wa.Top+wa.Bottom)/2 {
				top = logo.Bottom - h
			}
		}
		r := winapi.ClampToWorkArea(winapi.Rect{Left: left, Top: top, Right: left + w, Bottom: top + h})

		a.compact.Store(false)
		winapi.Hide(a.hwnd)
		winapi.SetRoundRegion(a.hwnd, 0, 0, 0)
		winapi.SetStyles(a.hwnd, a.fullStyle, a.fullEx)
		winapi.AllowTinySize(false)
		winapi.SetBounds(a.hwnd, r, a.pinned.Load())
		winapi.Show(a.hwnd)
		winapi.SetTopMost(a.hwnd, a.pinned.Load())
		a.w.Eval("window.onCompact && window.onCompact(false)")
	}
	a.cfg.Compact = on
	_ = config.Save(a.cfg)
}

// logoPress tracks a press on the compact logo with the real cursor (the page
// does not get fresh coordinates while the button is held): moving a few pixels
// starts a native window move, releasing first expands the window.
func (a *app) logoPress() {
	if !a.pressing.CompareAndSwap(false, true) {
		return
	}
	x0, y0 := winapi.CursorPos()
	go func() {
		defer a.pressing.Store(false)
		for winapi.PrimaryButtonDown() {
			x, y := winapi.CursorPos()
			if abs32(x-x0)+abs32(y-y0) > 3 {
				a.w.Dispatch(func() { winapi.StartDrag(a.hwnd) })
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		a.w.Dispatch(func() { a.setCompact(false) })
	}()
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// setPin must run on the UI thread.
func (a *app) setPin(on, notifyUI bool) {
	a.pinned.Store(on)
	a.cfg.Pinned = on
	winapi.SetTopMost(a.hwnd, on)
	_ = config.Save(a.cfg)
	if notifyUI {
		b, _ := json.Marshal(on)
		a.w.Eval("window.onPin && window.onPin(" + string(b) + ")")
	}
}

func (a *app) bind() {
	type initInfo struct {
		Config config.Config    `json:"config"`
		Langs  []translate.Lang `json:"langs"`
		Hotkey string           `json:"hotkey"`
		Notice string           `json:"notice"`
	}
	must(a.w.Bind("goInit", func() initInfo {
		return initInfo{Config: a.cfg, Langs: translate.Langs, Hotkey: hotkeyName, Notice: a.notice}
	}))
	// UI-owned fields only; window size, API base and model stay Go-owned.
	must(a.w.Bind("goSaveConfig", func(c config.Config) error {
		a.cfg.Mode, a.cfg.CustomTarget = c.Mode, c.CustomTarget
		a.cfg.Expanded, a.cfg.Instruction, a.cfg.Glossary = c.Expanded, c.Instruction, c.Glossary
		return config.Save(a.cfg)
	}))
	must(a.w.Bind("goSetPin", func(on bool) { a.setPin(on, false) }))
	must(a.w.Bind("goHide", func() { winapi.Hide(a.hwnd) }))
	must(a.w.Bind("goSetCompact", a.setCompact))
	must(a.w.Bind("goLogoPress", a.logoPress))
	must(a.w.Bind("goCancel", a.cancelCurrent))
	// Bound functions run on the UI thread: start the request and return at once.
	must(a.w.Bind("goTranslate", func(id int, req translate.Request) {
		ctx, cancel := context.WithCancel(context.Background())
		a.mu.Lock()
		if a.cancel != nil {
			a.cancel()
		}
		a.cancel = cancel
		a.mu.Unlock()
		go a.runTranslate(ctx, cancel, id, req)
	}))
}

func (a *app) runTranslate(ctx context.Context, cancel context.CancelFunc, id int, req translate.Request) {
	defer cancel()
	req.Target = req.ResolveTarget()
	a.emit(txEvent{ID: id, Type: "meta", Text: req.Target})
	out, err := a.client.Stream(ctx, req, func(d string) {
		a.emit(txEvent{ID: id, Type: "delta", Text: d})
	})
	switch {
	case errors.Is(err, context.Canceled) || ctx.Err() != nil:
		// Superseded or stopped; the page already ignores this id.
	case err != nil:
		a.emit(txEvent{ID: id, Type: "error", Text: err.Error()})
	default:
		a.emit(txEvent{ID: id, Type: "done", Text: out})
	}
}

func (a *app) cancelCurrent() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
}

func (a *app) emit(ev txEvent) {
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	js := "window.onTx && window.onTx(" + string(b) + ")"
	a.w.Dispatch(func() { a.w.Eval(js) })
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
