package testenv

import (
	"os"
	"strings"
)

var proxyVars = map[string]struct{}{
	"HTTP_PROXY":  {},
	"HTTPS_PROXY": {},
	"ALL_PROXY":   {},
	"NO_PROXY":    {},
}

func isProxyVar(key string) bool {
	_, ok := proxyVars[strings.ToUpper(key)]
	return ok
}

func isProductEnvVar(key string) bool {
	return strings.HasPrefix(key, "PEBBLE_") ||
		strings.HasPrefix(key, "BOT_HUB_") ||
		strings.HasPrefix(key, "PRD_")
}

func isHelperProcess() bool {
	if os.Getenv("PEBBLE_PERM_PROBE_CHILD") == "1" {
		return true
	}
	for _, entry := range os.Environ() {
		key, val, ok := strings.Cut(entry, "=")
		if !ok || val == "" {
			continue
		}
		if strings.HasPrefix(key, "PEBBLE_TEST_") && strings.HasSuffix(key, "_HELPER") {
			return true
		}
	}
	return false
}

// ScrubHostEnv unsets inherited proxy variables and live PEBBLE_*, BOT_HUB_*,
// and PRD_* environment variables in the current test process, and sets
// NO_PROXY=* / no_proxy=*.
//
// It is a no-op when running inside a permission-probe child
// (PEBBLE_PERM_PROBE_CHILD=1) or any PEBBLE_TEST_*_HELPER subprocess, and it
// preserves deliberate PEBBLE_TEST_* flags.
func ScrubHostEnv() {
	if isHelperProcess() {
		return
	}

	var toUnset []string
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			continue
		}
		if isProxyVar(key) {
			toUnset = append(toUnset, key)
			continue
		}
		if strings.HasPrefix(key, "PEBBLE_TEST_") {
			continue
		}
		if isProductEnvVar(key) {
			toUnset = append(toUnset, key)
		}
	}

	for _, key := range toUnset {
		_ = os.Unsetenv(key)
	}
	_ = os.Setenv("NO_PROXY", "*")
	_ = os.Setenv("no_proxy", "*")
}

// ScrubEnvSlice returns a copy of base with proxy variables, PEBBLE_*,
// BOT_HUB_*, and PRD_* variables stripped, and NO_PROXY=127.0.0.1,localhost /
// no_proxy=127.0.0.1,localhost appended for subprocess tests.
func ScrubEnvSlice(base []string) []string {
	out := make([]string, 0, len(base)+2)
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			continue
		}
		if isProxyVar(key) || isProductEnvVar(key) {
			continue
		}
		out = append(out, entry)
	}
	out = append(out, "NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
	return out
}
