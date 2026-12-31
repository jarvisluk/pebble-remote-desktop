package bridge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/desktop/v2wire"
)

func makePerf20270101cV2Frame(size int, key bool, seq uint32) []byte {
	if size < v2wire.FrameHeaderLen {
		size = v2wire.FrameHeaderLen
	}
	raw := acquireWSVideoRaw()
	if cap(raw) < size {
		raw = make([]byte, size)
	} else {
		raw = raw[:size]
	}
	clear(raw)
	raw[0] = v2wire.WireVersion
	raw[1] = v2wire.MsgVideoFrame
	if key {
		raw[3] = v2wire.FlagKey
	}
	binary.BigEndian.PutUint32(raw[16:20], seq)
	return raw
}

func makePerf20270101cCodecConfig(size int) []byte {
	if size < v2wire.FrameHeaderLen {
		size = v2wire.FrameHeaderLen
	}
	raw := acquireWSVideoRaw()
	if cap(raw) < size {
		raw = make([]byte, size)
	} else {
		raw = raw[:size]
	}
	clear(raw)
	raw[0] = v2wire.WireVersion
	raw[1] = v2wire.MsgCodecConfig
	return raw
}

func BenchmarkPerf20270101cWSProxyEnqueueSmallKeyframe(b *testing.B) {
	q := newWSProxyQueueInternal(wsProxyKindVideo, nil, nil, nil, nil)
	defer q.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		raw := makePerf20270101cV2Frame(512, true, uint32(i))
		q.EnqueueVideoRaw(websocket.MessageBinary, raw)
		if f, ok := q.PopNext(); ok {
			releaseWSQueuedFrame(f)
		}
	}
}

func BenchmarkPerf20270101cWSProxyEnqueueSmallPFrame(b *testing.B) {
	q := newWSProxyQueueInternal(wsProxyKindVideo, nil, nil, nil, nil)
	defer q.Close()
	q.EnqueueVideoRaw(websocket.MessageBinary, makePerf20270101cV2Frame(512, true, 0))
	if f, ok := q.PopNext(); ok {
		releaseWSQueuedFrame(f)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 1; i <= b.N; i++ {
		raw := makePerf20270101cV2Frame(512, false, uint32(i))
		q.EnqueueVideoRaw(websocket.MessageBinary, raw)
		if f, ok := q.PopNext(); ok {
			releaseWSQueuedFrame(f)
		}
	}
}

func BenchmarkPerf20270101cWSProxyEnqueueSmallPFrameContended(b *testing.B) {
	q := newWSProxyQueueInternal(wsProxyKindVideo, nil, nil, nil, nil)
	defer q.Close()
	q.EnqueueVideoRaw(websocket.MessageBinary, makePerf20270101cV2Frame(512, true, 0))
	if f, ok := q.PopNext(); ok {
		releaseWSQueuedFrame(f)
	}
	var seq atomic.Uint32
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var dst [4]wsQueuedFrame
		for pb.Next() {
			n := seq.Add(1)
			isKey := n%30 == 0
			raw := makePerf20270101cV2Frame(512, isKey, n)
			q.EnqueueVideoRaw(websocket.MessageBinary, raw)
			popped, _ := q.PopBatch(dst[:])
			for i := 0; i < popped; i++ {
				releaseWSQueuedFrame(dst[i])
			}
		}
	})
}

func BenchmarkPerf20270101cDecodeDesktopFrameJSONFast(b *testing.B) {
	jpeg := bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x12, 0x34, 0x56, 0x78}, 8192) // 64 KiB
	b64Std := base64.StdEncoding.EncodeToString(jpeg)
	b64Raw := base64.RawStdEncoding.EncodeToString(jpeg[:len(jpeg)-1]) // non-multiple of 4

	bodyStd := []byte(`{"ok":true,"width":1920,"height":1080,"jpegBase64":"` + b64Std + `"}`)
	bodyDataURL := []byte(`{"ok":true,"jpegBase64":"data:image/jpeg;base64,` + b64Std + `"}`)
	bodyRaw := []byte(`{"ok":true,"jpegBase64":"` + b64Raw + `"}`)

	b.Run("Std64K", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(bodyStd)))
		for i := 0; i < b.N; i++ {
			out, err := decodeDesktopFrameJSONFast(bodyStd)
			if err != nil || len(out) != len(jpeg) {
				b.Fatalf("decode failed: len=%d err=%v", len(out), err)
			}
		}
	})
	b.Run("DataURL64K", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(bodyDataURL)))
		for i := 0; i < b.N; i++ {
			out, err := decodeDesktopFrameJSONFast(bodyDataURL)
			if err != nil || len(out) != len(jpeg) {
				b.Fatalf("decode failed: len=%d err=%v", len(out), err)
			}
		}
	})
	b.Run("RawUnpadded64K", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(bodyRaw)))
		for i := 0; i < b.N; i++ {
			out, err := decodeDesktopFrameJSONFast(bodyRaw)
			if err != nil || len(out) != len(jpeg)-1 {
				b.Fatalf("decode failed: len=%d err=%v", len(out), err)
			}
		}
	})
}

func BenchmarkPerf20270101cRevealVaultItem(b *testing.B) {
	payload := `{"item":{"id":"it-1","kind":"login","title":"GitHub","username":"alice","url":"https://github.com","hosts":["github.com","api.github.com"],"tags":["work","prod"]},"secret":{"password":"super-secret-password-value","totpSecret":"JBSWY3DPEHPK3PXP","note":"recovery codes here","env":{"A":"1","B":"2"}},"totpCode":"123456","totpRemainingSec":18}`
	c := NewPebbleDaemonClient(PebbleDaemonConfig{
		BaseURL: "http://127.0.0.1:3789",
		Token:   "bench-token",
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(payload)),
					Request:    req,
				}, nil
			}),
		},
	})
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, status, err := c.RevealVaultItem(ctx, "it-1")
		if err != nil || status != http.StatusOK || out["secret"] == nil {
			b.Fatalf("RevealVaultItem failed: status=%d err=%v out=%v", status, err, out)
		}
	}
}

func TestPerf20270101cWSProxyEnqueueSmallFrames(t *testing.T) {
	q := newWSProxyQueueInternal(wsProxyKindVideo, nil, nil, nil, nil)

	// Codec config replacement should not leak or panic.
	q.EnqueueVideoRaw(websocket.MessageBinary, makePerf20270101cCodecConfig(128))
	q.EnqueueVideoRaw(websocket.MessageBinary, makePerf20270101cCodecConfig(128))

	// Small keyframe followed by small P-frame via EnqueueVideoRaw.
	kf := makePerf20270101cV2Frame(512, true, 1)
	kf[20] = 0xAA
	q.EnqueueVideoRaw(websocket.MessageBinary, kf)

	pf := makePerf20270101cV2Frame(512, false, 2)
	pf[20] = 0xBB
	q.EnqueueVideoRaw(websocket.MessageBinary, pf)

	// Pop codec config, keyframe, P-frame in order.
	f0, ok := q.PopNext()
	if !ok || f0.bytes()[1] != v2wire.MsgCodecConfig {
		t.Fatalf("expected codec config, got ok=%v", ok)
	}
	releaseWSQueuedFrame(f0)

	f1, ok := q.PopNext()
	if !ok || len(f1.bytes()) != 512 || f1.bytes()[20] != 0xAA {
		t.Fatalf("expected small keyframe payload 0xAA, got ok=%v len=%d", ok, len(f1.bytes()))
	}
	releaseWSQueuedFrame(f1)

	f2, ok := q.PopNext()
	if !ok || len(f2.bytes()) != 512 || f2.bytes()[20] != 0xBB {
		t.Fatalf("expected small p-frame payload 0xBB, got ok=%v len=%d", ok, len(f2.bytes()))
	}
	releaseWSQueuedFrame(f2)

	// Small keyframe via Enqueue (*bytes.Buffer path).
	buf := acquireWSFrameBuf()
	rawKF := make([]byte, 512)
	rawKF[0] = v2wire.WireVersion
	rawKF[1] = v2wire.MsgVideoFrame
	rawKF[3] = v2wire.FlagKey
	rawKF[20] = 0xCC
	buf.Write(rawKF)
	q.Enqueue(websocket.MessageBinary, buf)

	f3, ok := q.PopNext()
	if !ok || len(f3.bytes()) != 512 || f3.bytes()[20] != 0xCC {
		t.Fatalf("expected buffered small keyframe 0xCC, got ok=%v len=%d", ok, len(f3.bytes()))
	}
	releaseWSQueuedFrame(f3)

	// Enqueue into closed queue must cleanly release without panic.
	q.Close()
	q.EnqueueVideoRaw(websocket.MessageBinary, makePerf20270101cV2Frame(512, true, 3))
	bufClosed := acquireWSFrameBuf()
	bufClosed.Write(rawKF)
	q.Enqueue(websocket.MessageBinary, bufClosed)
}

func TestPerf20270101cDecodeDesktopFrameJSONFastParity(t *testing.T) {
	orig := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00}
	b64Std := base64.StdEncoding.EncodeToString(orig)
	b64Raw := base64.RawStdEncoding.EncodeToString(orig)

	cases := []struct {
		name    string
		body    string
		want    []byte
		wantErr bool
	}{
		{"std", `{"jpegBase64":"` + b64Std + `"}`, orig, false},
		{"std_ws", `{"jpegBase64":"  ` + b64Std + `\n"}`, orig, false},
		{"data_url", `{"jpegBase64":"data:image/jpeg;base64,` + b64Std + `"}`, orig, false},
		{"data_url_upper", `{"jpegBase64":"DATA:image/jpeg;base64, ` + b64Std + `"}`, orig, false},
		{"raw_unpadded", `{"jpegBase64":"` + b64Raw + `"}`, orig, false},
		{"escaped_fallback", `{"jpegBase64":"data:image\/jpeg;base64,` + b64Std + `"}`, orig, false},
		{"empty", `{"jpegBase64":""}`, nil, true},
		{"invalid_b64", `{"jpegBase64":"!!!"}`, nil, true},
		{"invalid_json", `{`, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeDesktopFrameJSONFast([]byte(tc.body))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %x", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !bytes.Equal(got, tc.want) {
				t.Fatalf("mismatch: got=%x want=%x", got, tc.want)
			}
		})
	}
}

func TestPerf20270101cRevealVaultItemParity(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "standard",
			body: `{"item":{"id":"it-1","kind":"login","title":"GitHub","username":"alice","url":"https://github.com","hosts":["github.com","api.github.com"],"tags":["work"]},"secret":{"password":"pw","totpSecret":"JBSWY3DPEHPK3PXP","note":"n","env":{"A":"1"}},"totpCode":"123456","totpRemainingSec":18}`,
		},
		{
			name: "unknown_field_fallback",
			body: `{"id":"vlt_1","secret":{"totpSecret":"ABC"},"extraField":{"nested":true}}`,
		},
		{
			name: "minimal_id_secret",
			body: `{"id":"vlt_real_01","secret":{"totpSecret":"JBSWY3DPEHPK3PXP"}}`,
		},
		{
			name: "error_response",
			body: `{"ok":false,"error":"locked","code":"VAULT_LOCKED","message":"Vault is locked"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewPebbleDaemonClient(PebbleDaemonConfig{
				BaseURL: "http://127.0.0.1:3789",
				Token:   "tok",
				HTTPClient: &http.Client{
					Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: http.StatusOK,
							Header:     http.Header{"Content-Type": {"application/json"}},
							Body:       io.NopCloser(strings.NewReader(tc.body)),
							Request:    req,
						}, nil
					}),
				},
			})
			got, status, err := c.RevealVaultItem(context.Background(), "it-1")
			if err != nil || status != http.StatusOK {
				t.Fatalf("RevealVaultItem failed: status=%d err=%v", status, err)
			}
			var want map[string]any
			if err := json.Unmarshal([]byte(tc.body), &want); err != nil {
				t.Fatalf("unmarshal want: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("RevealVaultItem parity mismatch:\ngot:  %#v\nwant: %#v", got, want)
			}
		})
	}
}
