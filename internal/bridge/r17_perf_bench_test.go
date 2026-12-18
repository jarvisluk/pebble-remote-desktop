package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"unsafe"
)

func legacyDecodeDesktopFrameJSON(body []byte) ([]byte, error) {
	var payload struct {
		JPEGBase64 string `json:"jpegBase64"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	rawB64 := trimASCIIWhitespaceBridge(payload.JPEGBase64)
	if idx := strings.IndexByte(rawB64, ','); idx >= 5 && strings.EqualFold(rawB64[:5], "data:") {
		rawB64 = trimASCIIWhitespaceBridge(rawB64[idx+1:])
	}
	src := unsafe.Slice(unsafe.StringData(rawB64), len(rawB64))
	dst := make([]byte, base64.StdEncoding.DecodedLen(len(src)))
	n, err := base64.StdEncoding.Decode(dst, src)
	if err != nil {
		n, err = base64.RawStdEncoding.Decode(dst, src)
		if err != nil {
			return nil, err
		}
	}
	return dst[:n], nil
}

func makeBenchFrameJSON(rawSize int, withDataURI bool) ([]byte, []byte) {
	raw := make([]byte, rawSize)
	raw[0] = 0xff
	raw[1] = 0xd8
	for i := 2; i < rawSize-2; i++ {
		raw[i] = byte((i * 31) ^ 0x5a)
	}
	raw[rawSize-2] = 0xff
	raw[rawSize-1] = 0xd9
	b64 := base64.StdEncoding.EncodeToString(raw)
	prefix := ""
	if withDataURI {
		prefix = "data:image/jpeg;base64,"
	}
	body := []byte(`{"width":1920,"height":1080,"jpegBase64":"` + prefix + b64 + `"}`)
	return raw, body
}

func TestR17DecodeDesktopFrameJSONFastEquivalence(t *testing.T) {
	for _, tc := range []struct {
		name        string
		size        int
		withDataURI bool
	}{
		{name: "raw_base64", size: 4096, withDataURI: false},
		{name: "data_uri_base64", size: 4096, withDataURI: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, body := makeBenchFrameJSON(tc.size, tc.withDataURI)
			got, err := decodeDesktopFrameJSONFast(body)
			if err != nil {
				t.Fatalf("decodeDesktopFrameJSONFast failed: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("decoded bytes mismatch: got %d bytes, want %d bytes", len(got), len(want))
			}
		})
	}
}

func BenchmarkR17DecodeDesktopFrameJSON_Before(b *testing.B) {
	_, body := makeBenchFrameJSON(64*1024, true)
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := legacyDecodeDesktopFrameJSON(body)
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR17DecodeDesktopFrameJSON_After(b *testing.B) {
	_, body := makeBenchFrameJSON(64*1024, true)
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := decodeDesktopFrameJSONFast(body)
		if err != nil || len(out) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkR17DaemonPermsRequestBuild_Before(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:4242", Token: "tok-test-secret"})
	ctx := context.Background()
	target := "host:mac-mini-m4"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reqURL := c.baseURL + "/api/desktop/permissions?target=" + url.QueryEscape(target)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil || req == nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkR17DaemonPermsRequestBuild_After(b *testing.B) {
	c := NewPebbleDaemonClient(PebbleDaemonConfig{BaseURL: "http://127.0.0.1:4242", Token: "tok-test-secret"})
	ctx := context.Background()
	target := "host:mac-mini-m4"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var qBuf [96]byte
		q := append(qBuf[:0], "target="...)
		q = appendQueryEscapedFast(q, target)
		req, err := c.newDaemonRequest(ctx, http.MethodGet, "/api/desktop/permissions", string(q), nil)
		if err != nil || req == nil {
			b.Fatal(err)
		}
	}
}
