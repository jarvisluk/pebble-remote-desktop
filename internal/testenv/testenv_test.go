package testenv

import (
	"os"
	"strings"
	"testing"
)

func envMap(entries []string) map[string]string {
	m := make(map[string]string, len(entries))
	for _, e := range entries {
		k, v, ok := strings.Cut(e, "=")
		if ok {
			m[k] = v
		}
	}
	return m
}

func TestScrubHostEnv(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("ALL_PROXY", "socks5://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	t.Setenv("all_proxy", "socks5://127.0.0.1:1")
	t.Setenv("PEBBLE_URL", "http://127.0.0.1:1")
	t.Setenv("PEBBLE_API_TOKEN", "poison")
	t.Setenv("BOT_HUB_SECRET", "poison")
	t.Setenv("PRD_ADDR", "127.0.0.1:1")
	t.Setenv("PEBBLE_TEST_KEEP", "1")
	t.Setenv("UNRELATED_TEST_VAR", "keep")

	ScrubHostEnv()

	for _, k := range []string{
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY",
		"http_proxy", "https_proxy", "all_proxy",
		"PEBBLE_URL", "PEBBLE_API_TOKEN", "BOT_HUB_SECRET", "PRD_ADDR",
	} {
		if _, ok := os.LookupEnv(k); ok {
			t.Errorf("expected %s to be unset", k)
		}
	}
	if got := os.Getenv("NO_PROXY"); got != "*" {
		t.Errorf("NO_PROXY=%q, want %q", got, "*")
	}
	if got := os.Getenv("no_proxy"); got != "*" {
		t.Errorf("no_proxy=%q, want %q", got, "*")
	}
	if got := os.Getenv("PEBBLE_TEST_KEEP"); got != "1" {
		t.Errorf("PEBBLE_TEST_KEEP=%q, want %q", got, "1")
	}
	if got := os.Getenv("UNRELATED_TEST_VAR"); got != "keep" {
		t.Errorf("UNRELATED_TEST_VAR=%q, want %q", got, "keep")
	}
}

func TestScrubHostEnvSkipsPermProbeChild(t *testing.T) {
	t.Setenv("PEBBLE_PERM_PROBE_CHILD", "1")
	t.Setenv("PEBBLE_URL", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")

	ScrubHostEnv()

	if got := os.Getenv("PEBBLE_URL"); got != "http://127.0.0.1:1" {
		t.Errorf("expected PEBBLE_URL preserved for perm probe child, got %q", got)
	}
	if got := os.Getenv("HTTP_PROXY"); got != "http://127.0.0.1:1" {
		t.Errorf("expected HTTP_PROXY preserved for perm probe child, got %q", got)
	}
}

func TestScrubHostEnvSkipsHelperSubprocess(t *testing.T) {
	t.Setenv("PEBBLE_TEST_FOO_HELPER", "1")
	t.Setenv("PRD_ADDR", "127.0.0.1:1")

	ScrubHostEnv()

	if got := os.Getenv("PRD_ADDR"); got != "127.0.0.1:1" {
		t.Errorf("expected PRD_ADDR preserved for helper subprocess, got %q", got)
	}
}

func TestScrubEnvSlice(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"HTTP_PROXY=http://127.0.0.1:1",
		"https_proxy=http://127.0.0.1:1",
		"ALL_PROXY=socks5://127.0.0.1:1",
		"NO_PROXY=example.com",
		"PEBBLE_URL=http://127.0.0.1:1",
		"PEBBLE_API_TOKEN=poison",
		"BOT_HUB_TOKEN=poison",
		"PRD_TOKEN=poison",
		"PEBBLE_TEST_FLAG=1",
		"HOME=/tmp/home",
	}

	got := ScrubEnvSlice(base)
	m := envMap(got)

	for _, k := range []string{
		"HTTP_PROXY", "https_proxy", "ALL_PROXY",
		"PEBBLE_URL", "PEBBLE_API_TOKEN", "BOT_HUB_TOKEN", "PRD_TOKEN", "PEBBLE_TEST_FLAG",
	} {
		if _, ok := m[k]; ok {
			t.Errorf("expected %s to be stripped from slice", k)
		}
	}
	if m["NO_PROXY"] != "127.0.0.1,localhost" {
		t.Errorf("NO_PROXY=%q, want 127.0.0.1,localhost", m["NO_PROXY"])
	}
	if m["no_proxy"] != "127.0.0.1,localhost" {
		t.Errorf("no_proxy=%q, want 127.0.0.1,localhost", m["no_proxy"])
	}
	if m["PATH"] != "/usr/bin" || m["HOME"] != "/tmp/home" {
		t.Errorf("unrelated vars lost: PATH=%q HOME=%q", m["PATH"], m["HOME"])
	}
	// Verify base was not mutated.
	if base[1] != "HTTP_PROXY=http://127.0.0.1:1" {
		t.Errorf("base slice mutated: %v", base)
	}
}
