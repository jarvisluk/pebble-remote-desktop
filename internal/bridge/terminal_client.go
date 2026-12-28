package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/coder/websocket"
	"github.com/jarvisluk/pebble-kit/terminal"
)

// FetchTerminalTargets returns the terminal target hosts reported by the linked Pebble daemon.
func (c *PebbleDaemonClient) FetchTerminalTargets(ctx context.Context) ([]terminal.TargetInfo, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}
	var resp struct {
		Targets []terminal.TargetInfo `json:"targets"`
	}
	if err := c.doDaemonJSON(ctx, http.MethodGet, "/api/terminal/targets", "", nil, &resp, "fetch terminal targets"); err != nil {
		return nil, err
	}
	return resp.Targets, nil
}

type openTerminalRequest struct {
	Target string `json:"target"`
	Cwd    string `json:"cwd"`
	Shell  string `json:"shell"`
	Cols   int    `json:"cols"`
	Rows   int    `json:"rows"`
}

// OpenTerminal asks the linked Pebble daemon to create an interactive terminal session
// on the specified mesh target (or local host if target is empty/"local").
func (c *PebbleDaemonClient) OpenTerminal(ctx context.Context, target, cwd, shell string, cols, rows int) (*terminal.SessionInfo, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}
	payload := openTerminalRequest{
		Target: strings.TrimSpace(target),
		Cwd:    strings.TrimSpace(cwd),
		Shell:  strings.TrimSpace(shell),
		Cols:   cols,
		Rows:   rows,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var meta terminal.SessionInfo
	if err := c.doDaemonJSON(ctx, http.MethodPost, "/api/terminals", "", body, &meta, "open terminal"); err != nil {
		return nil, err
	}
	return &meta, nil
}

// CloseTerminal closes an active terminal session on the linked Pebble daemon.
func (c *PebbleDaemonClient) CloseTerminal(ctx context.Context, termID string) error {
	if c == nil || c.baseURL == "" {
		return ErrPebbleDaemonUnreachable
	}
	termID = strings.TrimSpace(termID)
	if termID == "" {
		return nil
	}
	return c.doDaemonJSON(ctx, http.MethodDelete, "/api/terminals/"+url.PathEscape(termID), "", nil, nil, "close terminal")
}

// DialTerminalWebSocket dials the linked Pebble daemon's terminal WebSocket stream for termID.
func (c *PebbleDaemonClient) DialTerminalWebSocket(ctx context.Context, termID string) (*websocket.Conn, error) {
	if c == nil || c.baseURL == "" {
		return nil, ErrPebbleDaemonUnreachable
	}
	termID = strings.TrimSpace(termID)
	if termID == "" {
		return nil, fmt.Errorf("bridge: empty terminal id")
	}
	escapedID := url.PathEscape(termID)
	wsPath := "/api/terminals/" + escapedID + "/ws"
	wsURL, err := c.buildUpstreamWSURL(wsPath, "")
	if err != nil {
		wsURL = c.baseURL
		switch {
		case strings.HasPrefix(wsURL, "https://"):
			wsURL = "wss://" + strings.TrimPrefix(wsURL, "https://")
		case strings.HasPrefix(wsURL, "http://"):
			wsURL = "ws://" + strings.TrimPrefix(wsURL, "http://")
		}
		wsURL = strings.TrimRight(wsURL, "/") + wsPath
	}

	headers := make(http.Header, 2)
	if len(c.originHeaderSlice) > 0 {
		headers["Origin"] = c.originHeaderSlice
	} else {
		headers["Origin"] = []string{c.baseURL}
	}
	if auth := c.currentAuthState(); len(auth.authHeaderSlice) > 0 {
		headers["Authorization"] = auth.authHeaderSlice
	}
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: headers,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: dial terminal ws: %v", ErrPebbleDaemonUnreachable, err)
	}
	return conn, nil
}
