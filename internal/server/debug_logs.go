package server

import (
	"log"
	"net/http"

	"github.com/jarvisluk/pebble-kit/diaglog"
)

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

func (s *Server) diagLogHTTPHandler() *diaglog.HTTPHandler {
	s.diagLogsHTTPOnce.Do(func() {
		s.diagLogsHTTP = diaglog.NewHTTPHandler(diaglog.HTTPHandlerConfig{
			Store: s.getDiagLogs,
		})
	})
	return s.diagLogsHTTP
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
		log.Printf("[diag/%s][%s] %s %s", category, lvl, msg, diaglog.FormatFieldsRedacted(fields))
	}
}

func (s *Server) handleDebugLogsGet(w http.ResponseWriter, r *http.Request) {
	s.diagLogHTTPHandler().HandleGet(w, r)
}

func (s *Server) handleDebugLogsPost(w http.ResponseWriter, r *http.Request) {
	s.diagLogHTTPHandler().HandlePost(w, r)
}

func (s *Server) handleDebugLogsClear(w http.ResponseWriter, r *http.Request) {
	s.diagLogHTTPHandler().HandleClear(w, r)
}
