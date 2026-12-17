package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	defaultSpeedtestBytes   = 262144
	maxSpeedtestBytes       = 4194304
	speedtestChunkSize      = 65536
	maxSpeedtestUploadBytes = 8 << 20
	maxSpeedtestReportBytes = 64 << 10
)

var speedtestChunk [speedtestChunkSize]byte

func init() {
	for i := range speedtestChunk {
		speedtestChunk[i] = byte((i*31 + 17) & 0xff)
	}
}

type speedtestSummaryReport struct {
	RTTMinMs     float64 `json:"rttMinMs"`
	RTTAvgMs     float64 `json:"rttAvgMs"`
	RTTP95Ms     float64 `json:"rttP95Ms"`
	JitterMs     float64 `json:"jitterMs"`
	DownlinkMbps float64 `json:"downlinkMbps"`
	UplinkMbps   float64 `json:"uplinkMbps"`
	PayloadBytes int     `json:"payloadBytes"`
	Samples      int     `json:"samples"`
	Transport    string  `json:"transport"`
	Target       string  `json:"target"`
	Status       string  `json:"status"`
	Err          string  `json:"err"`
}

func parseSpeedtestBytes(r *http.Request) int {
	q := r.URL.Query()
	ping := strings.TrimSpace(q.Get("ping"))
	if ping == "1" || strings.EqualFold(ping, "true") {
		return 0
	}
	raw := strings.TrimSpace(q.Get("bytes"))
	if raw == "" {
		return defaultSpeedtestBytes
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return defaultSpeedtestBytes
	}
	if n < 0 {
		return 0
	}
	if n > maxSpeedtestBytes {
		return maxSpeedtestBytes
	}
	return n
}

func (s *Server) handleSpeedtestGet(w http.ResponseWriter, r *http.Request) {
	n := parseSpeedtestBytes(r)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Speedtest-Server-Ts", strconv.FormatInt(time.Now().UTC().UnixMilli(), 10))
	w.Header().Set("X-Speedtest-Bytes", strconv.Itoa(n))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(n))
	w.WriteHeader(http.StatusOK)

	remaining := n
	for remaining > 0 {
		chunk := remaining
		if chunk > len(speedtestChunk) {
			chunk = len(speedtestChunk)
		}
		if _, err := w.Write(speedtestChunk[:chunk]); err != nil {
			return
		}
		remaining -= chunk
	}
}

func (s *Server) handleSpeedtestPost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "application/json") {
		s.handleSpeedtestReportPost(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxSpeedtestUploadBytes)
	start := time.Now()
	n, err := io.Copy(io.Discard, r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "speedtest uplink payload too large")
			return
		}
		writeError(w, http.StatusBadRequest, "failed to read speedtest uplink payload")
		return
	}
	dur := time.Since(start)
	recvMs := float64(dur.Microseconds()) / 1000.0
	uplinkMbps := 0.0
	if dur > 0 && n > 0 {
		uplinkMbps = (float64(n) * 8.0) / dur.Seconds() / 1_000_000.0
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"bytes":        n,
		"serverRecvMs": math.Round(recvMs*100) / 100,
		"uplinkMbps":   math.Round(uplinkMbps*100) / 100,
		"serverTs":     time.Now().UTC().UnixMilli(),
	})
}

func (s *Server) handleSpeedtestReportPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSpeedtestReportBytes)
	var rep speedtestSummaryReport
	if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "speedtest report too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid speedtest summary payload")
		return
	}

	status := strings.TrimSpace(rep.Status)
	if status == "" {
		status = "ok"
	}
	target := strings.TrimSpace(rep.Target)
	if target == "" {
		target = "local"
	}
	transport := strings.TrimSpace(rep.Transport)
	if transport == "" {
		transport = "http"
	}
	level := "info"
	if rep.RTTAvgMs >= 150 || !strings.EqualFold(status, "ok") {
		level = "warn"
	}

	fields := map[string]string{
		"rttMinMs":     strconv.FormatFloat(rep.RTTMinMs, 'f', 2, 64),
		"rttAvgMs":     strconv.FormatFloat(rep.RTTAvgMs, 'f', 2, 64),
		"rttP95Ms":     strconv.FormatFloat(rep.RTTP95Ms, 'f', 2, 64),
		"jitterMs":     strconv.FormatFloat(rep.JitterMs, 'f', 2, 64),
		"downlinkMbps": strconv.FormatFloat(rep.DownlinkMbps, 'f', 2, 64),
		"uplinkMbps":   strconv.FormatFloat(rep.UplinkMbps, 'f', 2, 64),
		"payloadBytes": strconv.Itoa(rep.PayloadBytes),
		"samples":      strconv.Itoa(rep.Samples),
		"transport":    transport,
		"target":       target,
		"status":       status,
	}
	if errText := strings.TrimSpace(rep.Err); errText != "" {
		fields["err"] = errText
	}

	msg := fmt.Sprintf("desktop_speedtest target=%s rttAvg=%.1fms down=%.2fMbps up=%.2fMbps status=%s",
		target, rep.RTTAvgMs, rep.DownlinkMbps, rep.UplinkMbps, status)
	s.logDiag(level, "perf", msg, fields)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"recorded": true,
		"level":    level,
	})
}
