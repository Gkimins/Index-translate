package config

import (
	"encoding/json"
	"os"
	"path/filepath"

	"bilibili-translate/internal/translate"
)

// Config is the persisted client state. Field names are shared with the UI.
type Config struct {
	APIBase      string `json:"apiBase"`
	Model        string `json:"model"`
	Mode         string `json:"mode"`         // "en2zh" | "zh2en" | "auto" | "custom"
	CustomTarget string `json:"customTarget"` // target code when Mode == "custom"
	Pinned       bool   `json:"pinned"`
	Expanded     bool   `json:"expanded"`
	Instruction  string `json:"instruction"`
	Glossary     string `json:"glossary"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Compact      bool   `json:"compact"` // collapsed to the floating logo
	LogoPlaced   bool   `json:"logoPlaced"`
	LogoX        int    `json:"logoX"` // logo position, physical pixels
	LogoY        int    `json:"logoY"`
}

func Default() Config {
	return Config{
		APIBase:      translate.DefaultAPIBase,
		Model:        translate.DefaultModel,
		Mode:         "en2zh",
		CustomTarget: "ja",
		Width:        460,
		Height:       560,
	}
}

// Path returns %APPDATA%\IndexTranslate\config.json.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "IndexTranslate", "config.json"), nil
}

// Load reads the config, falling back to defaults for a missing/corrupt file or
// empty fields.
func Load() Config {
	cfg := Default()
	p, err := Path()
	if err != nil {
		return cfg
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return cfg
	}
	if json.Unmarshal(data, &cfg) != nil {
		return Default()
	}
	return cfg.normalized()
}

func (c Config) normalized() Config {
	d := Default()
	if c.APIBase == "" {
		c.APIBase = d.APIBase
	}
	if c.Model == "" {
		c.Model = d.Model
	}
	switch c.Mode {
	case "en2zh", "zh2en", "auto", "custom":
	default:
		c.Mode = d.Mode
	}
	if _, ok := translate.LangName(c.CustomTarget); !ok {
		c.CustomTarget = d.CustomTarget
	}
	if c.Width < 320 || c.Height < 300 {
		c.Width, c.Height = d.Width, d.Height
	}
	return c
}

// Save writes the config atomically.
func Save(c Config) error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c.normalized(), "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
