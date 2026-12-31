# Index Translate (Windows desktop client)

English | [中文](README.md)

A small Windows translator for the free public
[Index-Translate](https://index-translate.bilibili.com/v1) API, using the
`Index-Translate-35B-A3B` model. Written in Go (no cgo) with a WebView2 UI; prompts are
built exactly like the upstream [`call_api.py`](https://github.com/bilibili/Index-Translate/blob/main/inference/llm/call_api.py).

> **Disclaimer:** this is an unofficial, community-built client. It is not affiliated with,
> endorsed by, or supported by Bilibili. Use of the Index-Translate API is subject to
> Bilibili's terms of service.

## Features

- **Small window**: pin it on top (📌) or hide it to the tray (`—` / `Esc` / close button).
- **Compact floating-logo mode**: click the `译` toolbar button to collapse the window to
  a small always-on-top floating icon. Click it to expand, drag it to move; position and
  collapsed/expanded state are remembered.
- **Global hotkey `Ctrl+Alt+T`**: show/hide the window from anywhere. Clicking the tray
  icon also toggles it; right-click the tray icon to pin or exit.
- **Language modes**: `英→中` (EN→ZH, default), `中→英` (ZH→EN), `自动` (auto), or `其他…`
  (other) for any supported target language.
  - `Ctrl+Shift+S` / `⇄` switches between EN→ZH and ZH→EN (and re-translates).
  - **Auto mode**: if the first letter of the input is English (Latin), translate to
    Chinese; otherwise translate to English.
- **Text + image input**: paste an image with `Ctrl+V` (screenshots work), drag one in,
  or click `图片` (image). Text typed alongside an image is sent as reference text.
- The input box grows with its content; `Ctrl+Enter` translates, and clicking the button again stops.
- **Expand (`要求▾`)**: write your own translation requirements (one per line) and a glossary
  (`term:translation, …` or JSON). Same semantics as `call_api.py --instruction/--glossary`.
- Output streams in as it arrives; `复制` (copy) copies it.

## Build

Requires Go (version per `go.mod`) and the Microsoft Edge WebView2 Runtime (preinstalled on Windows 10 21H2+ / 11).

```bash
CGO_ENABLED=0 go build -ldflags "-H windowsgui -s -w" -o IndexTranslate.exe .
```

## Test

```bash
go vet ./... && go test ./...
# Live API tests (network):
INDEX_TRANSLATE_LIVE=1 INDEX_TRANSLATE_IMAGE=path/to/text.png go test ./internal/translate -run Live -v
```

`internal/translate/testdata/prompts.json` holds golden prompts generated from
`call_api.py`; regenerate with `python -X utf8 scripts/gen_golden.py` after changing the
Python prompt logic.

## Configuration

Settings are saved to `%APPDATA%\IndexTranslate\config.json` (mode, pin, expanded panel,
requirements, glossary, window size, floating-logo position). Edit `apiBase` / `model`
there to point at another OpenAI-compatible Index-Translate server. Set
`INDEX_TRANSLATE_DEBUG=1` to enable the WebView2 DevTools.

## Layout

```
main.go                     window, bindings, tray/hotkey/compact-mode wiring
ui/index.html               embedded UI
internal/translate/         prompt building (port of call_api.py), auto-detect, SSE client
internal/config/            JSON settings
internal/winapi/            Win32: topmost, show/hide, close-to-tray, tray icon, global hotkey, floating logo
assets/icon.ico              app/tray icon
```

## License

[Apache License 2.0](LICENSE). The prompt-building logic in `internal/translate` is ported from
[bilibili/Index-Translate](https://github.com/bilibili/Index-Translate/blob/main/inference/llm/call_api.py) (Apache-2.0); see [NOTICE](NOTICE).
