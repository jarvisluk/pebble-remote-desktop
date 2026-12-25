package main

import (
	"strings"
	"testing"
)

func TestNormalizeTrayLocale(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "en"},
		{"C.UTF-8", "en"},
		{"en_US.UTF-8", "en"},
		{"zh_CN.UTF-8", "zh-CN"},
		{"zh-Hans-CN", "zh-CN"},
		{"zh_TW.UTF-8", "zh-TW"},
		{"zh-Hant-TW", "zh-TW"},
		{"zh_HK.UTF-8", "zh-TW"},
		{"ja_JP.UTF-8", "ja"},
		{"ko_KR.UTF-8", "ko"},
		{"ru_RU.UTF-8", "ru"},
		{"es_ES.UTF-8", "es"},
		{"fr_FR.UTF-8", "fr"},
		{"de_DE.UTF-8", "de"},
	}
	for _, tc := range cases {
		if got := normalizeTrayLocale(tc.in); got != tc.want {
			t.Errorf("normalizeTrayLocale(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTrayStringsAllNineLocales(t *testing.T) {
	catalog := loadTrayCatalog()
	for _, loc := range supportedTrayLocales {
		entry, ok := catalog[loc]
		if !ok {
			t.Fatalf("tray_i18n.json missing locale %q", loc)
		}
		resolved := trayStringsForLocale(loc)
		for name, val := range map[string]string{
			"Open":          resolved.Open,
			"DataDir":       resolved.DataDir,
			"LaunchAtLogin": resolved.LaunchAtLogin,
			"StartHidden":   resolved.StartHidden,
			"Quit":          resolved.Quit,
		} {
			if strings.TrimSpace(val) == "" {
				t.Errorf("locale %q field %s is empty", loc, name)
			}
		}
		if loc != "en" && entry.Quit == "" {
			t.Errorf("locale %q missing direct Quit entry", loc)
		}
	}
}
