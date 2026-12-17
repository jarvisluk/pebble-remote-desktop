package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/jarvisluk/pebble-kit/diaglog"
)

const maxDebugLogsPostBodyBytes = 256 << 10

func (s *Server) getDiagLogs() *diaglog.Store {
	if s == nil {
		return nil
	}
	if s.diagLogs != nil {
		return s.diagLogs
	}
	s.diagLogsOnce.Do(func() {
		s.fallbackDiagLogs = diaglog.NewStore("", diaglog.DefaultCapacity)
	})
	return s.fallbackDiagLogs
}

func (s *Server) logDiag(level, category, msg string, fields map[string]string) {
	st := s.getDiagLogs()
	if st == nil {
		return
	}
	lvl := diaglog.NormalizeLevel(level)
	st.Append(diaglog.Entry{
		Level:      lvl,
		Source:     "server",
		SourceID:   s.nodeID,
		SourceName: s.hostname,
		Category:   category,
		Message:    msg,
		Fields:     fields,
	})
	if lvl == "warn" || lvl == "error" {
		log.Printf("[diag/%s][%s] %s %v", category, lvl, msg, fields)
	}
}

func (s *Server) handleDebugLogsGet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var sinceSeq uint64
	if raw := strings.TrimSpace(q.Get("sinceSeq")); raw != "" {
		if v, err := strconv.ParseUint(raw, 10, 64); err == nil {
			sinceSeq = v
		}
	}
	var sinceTS int64
	if raw := strings.TrimSpace(q.Get("sinceTs")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			sinceTS = v
		}
	}
	limit := 200
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	filter := diaglog.QueryFilter{
		Source:   q.Get("source"),
		SourceID: q.Get("sourceId"),
		Category: q.Get("category"),
		Level:    q.Get("level"),
		Query:    q.Get("q"),
		SinceSeq: sinceSeq,
		SinceTS:  sinceTS,
		Limit:    limit,
	}
	res := s.getDiagLogs().Query(filter)
	writeJSON(w, http.StatusOK, map[string]any{
		"entries":   res.Entries,
		"latestSeq": res.LatestSeq,
		"sources":   res.Sources,
		"total":     res.Total,
		"enabled":   true,
	})
}

func (s *Server) handleDebugLogsPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDebugLogsPostBodyBytes)
	var req struct {
		Source     string          `json:"source"`
		SourceID   string          `json:"sourceId"`
		SourceName string          `json:"sourceName"`
		Entries    []diaglog.Entry `json:"entries"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "debug log payload too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid debug log payload")
		return
	}
	if len(req.Entries) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"accepted": 0})
		return
	}
	if len(req.Entries) > diaglog.MaxBatchEntries {
		req.Entries = req.Entries[len(req.Entries)-diaglog.MaxBatchEntries:]
	}
	defaultSource := strings.TrimSpace(req.Source)
	if defaultSource == "" {
		defaultSource = strings.TrimSpace(r.Header.Get("X-Pebble-Client"))
	}
	defaultSourceID := strings.TrimSpace(req.SourceID)
	if defaultSourceID == "" {
		defaultSourceID = strings.TrimSpace(r.Header.Get("X-Pebble-Client-Id"))
	}
	defaultSourceName := strings.TrimSpace(req.SourceName)
	for i := range req.Entries {
		if strings.TrimSpace(req.Entries[i].Source) == "" {
			req.Entries[i].Source = defaultSource
		}
		if strings.TrimSpace(req.Entries[i].SourceID) == "" {
			req.Entries[i].SourceID = defaultSourceID
		}
		if strings.TrimSpace(req.Entries[i].SourceName) == "" {
			req.Entries[i].SourceName = defaultSourceName
		}
	}
	stored := s.getDiagLogs().AppendBatch(req.Entries)
	var latestSeq uint64
	if len(stored) > 0 {
		latestSeq = stored[len(stored)-1].Seq
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accepted":  len(stored),
		"latestSeq": latestSeq,
	})
}

func (s *Server) handleDebugLogsClear(w http.ResponseWriter, _ *http.Request) {
	s.getDiagLogs().Clear()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
