package bridge

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestR16BridgePerfParity(t *testing.T) {
	// 1. appendQueryEscapedFast parity with url.QueryEscape.
	for _, s := range []string{"local", "host:mac-mini-01", "hello world/a?b=c&d=e", "日本語"} {
		got := string(appendQueryEscapedFast(nil, s))
		want := url.QueryEscape(s)
		if got != want {
			t.Fatalf("appendQueryEscapedFast(%q) = %q, want %q", s, got, want)
		}
	}

	// 2. appendDesktopPermissionRequestJSON parity with json.Marshal.
	type legacyReq struct {
		Target       string `json:"target"`
		Permission   string `json:"permission"`
		OpenSettings bool   `json:"openSettings"`
		Reset        bool   `json:"reset,omitempty"`
	}
	for _, tc := range []legacyReq{
		{Target: "local", Permission: "screen_recording", OpenSettings: true, Reset: false},
		{Target: "host:mac-1", Permission: "accessibility", OpenSettings: false, Reset: true},
		{Target: `host:"quoted"`, Permission: `a&b`, OpenSettings: true, Reset: true},
	} {
		got := appendDesktopPermissionRequestJSON(nil, tc.Target, tc.Permission, tc.OpenSettings, tc.Reset)
		want, err := json.Marshal(tc)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("appendDesktopPermissionRequestJSON mismatch:\n got=%s\nwant=%s", got, want)
		}
	}

	// 3. parseDaemonHTTPError parity (fast path, escaped fallback, raw fallback).
	e1 := parseDaemonHTTPError(403, []byte(`{"error":"screen recording denied","code":"screen_recording_denied"}`))
	if e1.StatusCode != 403 || e1.Message != "screen recording denied" || e1.Code != "screen_recording_denied" {
		t.Fatalf("unexpected e1: %+v", e1)
	}
	e2 := parseDaemonHTTPError(400, []byte(`{"error":"bad \"quote\"","code":"bad_req"}`))
	if e2.Message != `bad "quote"` || e2.Code != "bad_req" {
		t.Fatalf("unexpected e2: %+v", e2)
	}
	e3 := parseDaemonHTTPError(502, []byte("plain upstream error"))
	if e3.Message != "plain upstream error" || e3.Code != "" {
		t.Fatalf("unexpected e3: %+v", e3)
	}

	// 4. extractTOTPSecretFast parity.
	if sec, ok := extractTOTPSecretFast([]byte(`{"ok":true,"secret":{"totpSecret":"JBSWY3DPEHPK3PXP","username":"alice"}}`)); !ok || sec != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("unexpected totp fast result: ok=%v sec=%q", ok, sec)
	}
	if _, ok := extractTOTPSecretFast([]byte(`{"secret":{"totpSecret":"escaped\"val"}}`)); ok {
		t.Fatalf("expected escaped totpSecret to fall back")
	}
}

func BenchmarkR16_QueryEscape_Legacy(b *testing.B) {
	target := "host:mac-mini-studio"
	var buf [192]byte
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		ub := append(buf[:0], "http://127.0.0.1:3789/api/desktop/frame?raw=1&target="...)
		ub = append(ub, url.QueryEscape(target)...)
		if len(ub) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR16_QueryEscape_FastAppend(b *testing.B) {
	target := "host:mac-mini-studio"
	var buf [192]byte
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		ub := append(buf[:0], "http://127.0.0.1:3789/api/desktop/frame?raw=1&target="...)
		ub = appendQueryEscapedFast(ub, target)
		if len(ub) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR16_DesktopPermReqJSON_LegacyMarshal(b *testing.B) {
	type payload struct {
		Target       string `json:"target"`
		Permission   string `json:"permission"`
		OpenSettings bool   `json:"openSettings"`
		Reset        bool   `json:"reset,omitempty"`
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		raw, err := json.Marshal(payload{
			Target:       "local",
			Permission:   "screen_recording",
			OpenSettings: true,
			Reset:        false,
		})
		if err != nil || len(raw) == 0 {
			b.Fatal("marshal failed")
		}
	}
}

func BenchmarkR16_DesktopPermReqJSON_FastAppend(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		raw := appendDesktopPermissionRequestJSON(make([]byte, 0, 128), "local", "screen_recording", true, false)
		if len(raw) == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR16_ParseDaemonHTTPError_LegacyUnmarshal(b *testing.B) {
	body := []byte(`{"error":"screen recording permission required","code":"screen_recording_denied"}`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var errResp struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.Unmarshal(body, &errResp)
		msg := strings.TrimSpace(errResp.Error)
		if msg == "" {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR16_ParseDaemonHTTPError_FastScan(b *testing.B) {
	body := []byte(`{"error":"screen recording permission required","code":"screen_recording_denied"}`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		e := parseDaemonHTTPError(403, body)
		if e.Message == "" || e.Code == "" {
			b.Fatal("empty")
		}
	}
}

func BenchmarkR16_ExtractTOTPSecret_LegacyUnmarshal(b *testing.B) {
	body := []byte(`{"ok":true,"item":{"id":"vault-1","title":"GitHub"},"secret":{"username":"jarvis","password":"redacted","totpSecret":"JBSWY3DPEHPK3PXP"}}`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var out revealVaultItemTOTPResponse
		if err := json.Unmarshal(body, &out); err != nil || out.Secret.TOTPSecret == "" {
			b.Fatal("decode failed")
		}
	}
}

func BenchmarkR16_ExtractTOTPSecret_FastScan(b *testing.B) {
	body := []byte(`{"ok":true,"item":{"id":"vault-1","title":"GitHub"},"secret":{"username":"jarvis","password":"redacted","totpSecret":"JBSWY3DPEHPK3PXP"}}`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sec, ok := extractTOTPSecretFast(body)
		if !ok || sec == "" {
			b.Fatal("fast scan failed")
		}
	}
}
