# Index Translate（Windows 桌面客户端）

[English](README.en.md) | 中文

基于 B 站免费公开的
[Index-Translate](https://index-translate.bilibili.com/v1) API 开发的小型 Windows 翻译客户端，
使用 `Index-Translate-35B-A3B` 模型。用 Go 编写（不依赖 cgo），界面基于 WebView2；提示词构建方式
与上游 [`call_api.py`](https://github.com/bilibili/Index-Translate/blob/main/inference/llm/call_api.py) 完全一致。

> **免责声明：** 本项目为非官方的社区客户端，与哔哩哔哩（Bilibili）无任何关联，
> 亦未获其认可或支持。Index-Translate API 的使用须遵守 Bilibili 的服务条款。

## 功能特性

- **小窗口**：可置顶（📌）或隐藏到系统托盘（`—` / `Esc` / 关闭按钮）。
- **悬浮图标模式**：点击工具栏的 `译` 按钮，窗口收起为一个常驻置顶的小图标；点击图标展开，
  拖动图标可移动位置；位置与收起/展开状态会被记住。
- **全局快捷键 `Ctrl+Alt+T`**：在任意位置显示/隐藏窗口。点击托盘图标同样可切换；右键托盘图标可置顶或退出。
- **语言模式**：`英→中`（默认）、`中→英`、`自动`，以及 `其他…` 下拉框可选择其他目标语言。
  - `Ctrl+Shift+S` / `⇄` 按钮在 英→中 和 中→英 之间切换（并重新翻译）。
  - **自动模式**：若输入的首个字母是英文（拉丁字母），则译为中文；否则译为英文。
- **文本 + 图片输入**：可用 `Ctrl+V` 粘贴图片（截图可用）、拖拽图片，或点击 `图片` 按钮选择文件。
  图片旁输入的文字会作为参考文本一并发送。
- 输入框随内容自动增高；`Ctrl+Enter` 翻译，再次点击按钮可停止。
- **展开（`要求▾`）**：可填写自定义翻译要求（每行一条）和术语表（`术语:译法, ...` 或 JSON），
  语义与 `call_api.py` 的 `--instruction` / `--glossary` 完全一致。
- 译文以流式方式实时显示；`复制` 按钮一键复制。

## 构建

需要 Go（版本见 `go.mod`）和 Microsoft Edge WebView2 Runtime（Windows 10 21H2+ / Windows 11 已预装）。

```bash
CGO_ENABLED=0 go build -ldflags "-H windowsgui -s -w" -o IndexTranslate.exe .
```

## 测试

```bash
go vet ./... && go test ./...
# 真实 API 测试（需要联网）：
INDEX_TRANSLATE_LIVE=1 INDEX_TRANSLATE_IMAGE=path/to/text.png go test ./internal/translate -run Live -v
```

`internal/translate/testdata/prompts.json` 保存了由 `call_api.py` 生成的基准提示词；修改 Python
端的提示词逻辑后，运行 `python -X utf8 scripts/gen_golden.py` 重新生成。

## 配置

配置保存在 `%APPDATA%\IndexTranslate\config.json`（语言模式、置顶、展开面板、翻译要求、术语表、
窗口大小、悬浮图标位置等）。可编辑其中的 `apiBase` / `model` 字段指向其他兼容 OpenAI 协议的
Index-Translate 服务。设置环境变量 `INDEX_TRANSLATE_DEBUG=1` 可启用 WebView2 开发者工具。

## 目录结构

```
main.go                     窗口、绑定函数、托盘与快捷键的接入逻辑
ui/index.html                内嵌界面
internal/translate/          提示词构建（call_api.py 的 Go 移植）、语言自动检测、SSE 客户端
internal/config/              JSON 配置读写
internal/winapi/              Win32 接口：置顶、显示/隐藏、关闭到托盘、托盘图标、全局快捷键、悬浮图标
assets/icon.ico               应用/托盘图标
```

## 许可证

[Apache License 2.0](LICENSE)。`internal/translate` 中的提示词构建逻辑移植自
[bilibili/Index-Translate](https://github.com/bilibili/Index-Translate/blob/main/inference/llm/call_api.py)（Apache-2.0），详见 [NOTICE](NOTICE)。
