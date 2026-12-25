package main

import (
	_ "embed"
	"encoding/json"
	"os"
	"strings"
)

//go:embed assets/tray_i18n.json
var trayI18nRaw []byte

type trayStrings struct {
	Open          string `json:"web_tray_open"`
	DataDir       string `json:"web_tray_data_dir"`
	LaunchAtLogin string `json:"web_tray_launch_at_login"`
	StartHidden   string `json:"web_tray_start_hidden"`
	Quit          string `json:"web_tray_quit"`
}

var defaultTrayStrings = trayStrings{
	Open:          "Open Pebble Remote Desktop",
	DataDir:       "Open Data Folder",
	LaunchAtLogin: "Launch at Login",
	StartHidden:   "Start Without Window",
	Quit:          "Quit",
}

var supportedTrayLocales = []string{
	"en", "zh-CN", "zh-TW", "ja", "ko", "ru", "es", "fr", "de",
}

func normalizeTrayLocale(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexAny(s, ".@:"); idx >= 0 {
		s = s[:idx]
	}
	lower := strings.ToLower(strings.ReplaceAll(s, "_", "-"))
	if lower == "" || lower == "c" || lower == "posix" || lower == "system" {
		return "en"
	}
	if strings.HasPrefix(lower, "zh-hant") ||
		strings.HasPrefix(lower, "zh-tw") ||
		strings.HasPrefix(lower, "zh-hk") ||
		strings.HasPrefix(lower, "zh-mo") {
		return "zh-TW"
	}
	switch {
	case strings.HasPrefix(lower, "zh"):
		return "zh-CN"
	case strings.HasPrefix(lower, "ja"):
		return "ja"
	case strings.HasPrefix(lower, "ko"):
		return "ko"
	case strings.HasPrefix(lower, "ru"):
		return "ru"
	case strings.HasPrefix(lower, "es"):
		return "es"
	case strings.HasPrefix(lower, "fr"):
		return "fr"
	case strings.HasPrefix(lower, "de"):
		return "de"
	default:
		return "en"
	}
}

func detectTrayLocale() string {
	for _, key := range []string{"PEBBLE_LOCALE", "LC_ALL", "LC_MESSAGES", "LANGUAGE", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			norm := normalizeTrayLocale(v)
			if norm != "en" || strings.HasPrefix(strings.ToLower(v), "en") {
				return norm
			}
		}
	}
	if osTag := detectOSTrayLocale(); osTag != "" {
		return normalizeTrayLocale(osTag)
	}
	return "en"
}

func loadTrayCatalog() map[string]trayStrings {
	var catalog map[string]trayStrings
	if err := json.Unmarshal(trayI18nRaw, &catalog); err != nil {
		return map[string]trayStrings{"en": defaultTrayStrings}
	}
	return catalog
}

func trayStringsForLocale(locale string) trayStrings {
	catalog := loadTrayCatalog()
	norm := normalizeTrayLocale(locale)
	base := defaultTrayStrings
	if en, ok := catalog["en"]; ok {
		base = mergeTrayFallback(en, base)
	}
	if loc, ok := catalog[norm]; ok {
		return mergeTrayFallback(loc, base)
	}
	return base
}

func mergeTrayFallback(primary, fallback trayStrings) trayStrings {
	if strings.TrimSpace(primary.Open) == "" {
		primary.Open = fallback.Open
	}
	if strings.TrimSpace(primary.DataDir) == "" {
		primary.DataDir = fallback.DataDir
	}
	if strings.TrimSpace(primary.LaunchAtLogin) == "" {
		primary.LaunchAtLogin = fallback.LaunchAtLogin
	}
	if strings.TrimSpace(primary.StartHidden) == "" {
		primary.StartHidden = fallback.StartHidden
	}
	if strings.TrimSpace(primary.Quit) == "" {
		primary.Quit = fallback.Quit
	}
	return primary
}
