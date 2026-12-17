package server

import (
	"net/http"

	"github.com/jarvisluk/pebble-kit/diaglog"
)

const (
	defaultSpeedtestBytes   = 262144
	maxSpeedtestBytes       = 4194304
	maxSpeedtestReportBytes = 64 << 10
)

func (s *Server) getSpeedtestHandler() *diaglog.SpeedtestHandler {
	s.speedtestOnce.Do(func() {
		s.speedtestHandler = diaglog.NewSpeedtestHandler(diaglog.SpeedtestConfig{
			Store:           s.getDiagLogs,
			Telemetry:       s.logDiag,
			HostID:          func() string { return s.nodeID },
			Source:          "server",
			SourceID:        s.nodeID,
			SourceName:      s.hostname,
			DefaultGetBytes: defaultSpeedtestBytes,
			MaxBytes:        maxSpeedtestBytes,
			MaxReportBytes:  maxSpeedtestReportBytes,
		})
	})
	return s.speedtestHandler
}

func (s *Server) handleSpeedtestGet(w http.ResponseWriter, r *http.Request) {
	s.getSpeedtestHandler().HandleProbe(w, r)
}

func (s *Server) handleSpeedtestPost(w http.ResponseWriter, r *http.Request) {
	s.getSpeedtestHandler().HandleProbe(w, r)
}
