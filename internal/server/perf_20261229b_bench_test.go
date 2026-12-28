package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func BenchmarkDecodeJSON_Medium_20261229b(b *testing.B) {
	payload := `{"targetNodeId":"node-1","challengeId":"ch-1","nonce":"n-1","itemId":"item-1","mode":"auto","confirmedBy":"owner","notes":"` + strings.Repeat("a", 2048) + `"}`
	type sampleReq struct {
		TargetNodeID string `json:"targetNodeId"`
		ChallengeID  string `json:"challengeId"`
		Nonce        string `json:"nonce"`
		ItemID       string `json:"itemId"`
		Mode         string `json:"mode"`
		ConfirmedBy  string `json:"confirmedBy"`
		Notes        string `json:"notes"`
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := &http.Request{Body: io.NopCloser(strings.NewReader(payload))}
		var dst sampleReq
		if err := decodeJSON(req, &dst, false); err != nil {
			b.Fatalf("decodeJSON: %v", err)
		}
	}
}

func BenchmarkAutofillExecute_ReadAndDecode_20261229b(b *testing.B) {
	st := newSettingsStore("")
	f := false
	_, _ = st.Patch(HostSettingsPatch{RequireBiometricAutofill: &f})
	s := &Server{nodeID: "node-1", settings: st}
	body := []byte(`{"challengeId":"ch-123","nonce":"nonce-456","itemId":"item-789","targetNodeId":"node-1","mode":"clipboard","confirmedBy":"owner-1"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/autofill/execute", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.handleAutofillExecute(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusServiceUnavailable {
			b.Fatalf("unexpected status: %d body=%s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkUpdatePeerOffer_ReadBody_20261229b(b *testing.B) {
	s := &Server{nodeID: "node-1", settings: newSettingsStore("")}
	// Same offer repeated triggers peer offer dedup immediately after JSON decode.
	body := []byte(`{"peerId":"peer-bench-1","version":"1.2.40","arch":"arm64","os":"darwin","url":"http://127.0.0.1:9/update.bin","sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/update/peer-offer", bytes.NewReader(body))
		req.RemoteAddr = "127.0.0.1:45678"
		rec := httptest.NewRecorder()
		s.handleUpdatePeerOffer(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("unexpected status: %d body=%s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkDecodeMeshLeaveScope_Large_20261229b(b *testing.B) {
	payload := `{"scope":"self","pad":"` + strings.Repeat("p", 512) + `"}`
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := &http.Request{Body: io.NopCloser(strings.NewReader(payload))}
		scope, err := decodeMeshLeaveScope(req)
		if err != nil || scope != "self" {
			b.Fatalf("unexpected scope=%q err=%v", scope, err)
		}
	}
}

func BenchmarkSetQueryParamFast_Replace_20261229b(b *testing.B) {
	rawQuery := "display=0&quality=high&name=old-report.pdf&token=abc123&mode=download"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := setQueryParamFast(rawQuery, "name", "new-report.pdf")
		if len(out) == 0 {
			b.Fatal("empty output")
		}
	}
}
