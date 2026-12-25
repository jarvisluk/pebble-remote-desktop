package main

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	singleInstanceLockFileName     = "desktop-shell.lock"
	singleInstanceEndpointFileName = "desktop-shell.ipc.json"
	singleInstanceAllowMultiEnvVar = "PEBBLE_ALLOW_MULTI_INSTANCE"
	singleInstanceMaxRequestBytes  = 16 * 1024
	singleInstanceNotifyTimeout    = 1500 * time.Millisecond
	singleInstanceDialTimeout      = 400 * time.Millisecond
	singleInstanceIOGraceTimeout   = 2 * time.Second
)

var errSingleInstanceAlreadyLocked = errors.New("single-instance lock already held")

type singleInstanceOptions struct {
	StartHidden   bool
	Args          []string
	NotifyTimeout time.Duration
	Getenv        func(string) string
}

type singleInstanceEndpoint struct {
	PID   int    `json:"pid"`
	Addr  string `json:"addr"`
	Token string `json:"token"`
}

type singleInstanceWakeRequest struct {
	Token       string   `json:"token"`
	Action      string   `json:"action"`
	StartHidden bool     `json:"startHidden,omitempty"`
	Args        []string `json:"args,omitempty"`
}

type singleInstanceWakeResponse struct {
	OK bool `json:"ok"`
}

// singleInstanceGuard enforces a single Wails desktop shell process per stateDir
// using an OS-level non-blocking exclusive file lock plus an authenticated local
// loopback IPC channel so secondary launches wake and focus the primary window
// (including recreating a tray-hibernated WebView) before exiting cleanly.
type singleInstanceGuard struct {
	lockFile     *os.File
	endpointPath string
	listener     net.Listener
	token        string

	mu          sync.Mutex
	wakeHandler func(singleInstanceWakeRequest)
	pendingWake *singleInstanceWakeRequest
	closed      bool

	closeOnce sync.Once
	doneCh    chan struct{}
}

func shouldBypassSingleInstance(getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}
	v := strings.ToLower(strings.TrimSpace(getenv(singleInstanceAllowMultiEnvVar)))
	return v == "1" || v == "true" || v == "yes"
}

func acquireSingleInstance(stateDir string, opts singleInstanceOptions) (guard *singleInstanceGuard, isPrimary bool, err error) {
	if shouldBypassSingleInstance(opts.Getenv) {
		return nil, true, nil
	}
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return nil, true, errors.New("empty state directory")
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, true, fmt.Errorf("create state dir: %w", err)
	}

	lockPath := filepath.Join(stateDir, singleInstanceLockFileName)
	endpointPath := filepath.Join(stateDir, singleInstanceEndpointFileName)

	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, true, fmt.Errorf("open lock file: %w", err)
	}

	if err := tryLockSingleInstanceFile(lockFile); err != nil {
		_ = lockFile.Close()
		if errors.Is(err, errSingleInstanceAlreadyLocked) {
			action := "show"
			if opts.StartHidden {
				action = "ping"
			}
			timeout := opts.NotifyTimeout
			if timeout <= 0 {
				timeout = singleInstanceNotifyTimeout
			}
			notifyErr := notifyRunningSingleInstance(endpointPath, singleInstanceWakeRequest{
				Action:      action,
				StartHidden: opts.StartHidden,
				Args:        append([]string(nil), opts.Args...),
			}, timeout)
			return nil, false, notifyErr
		}
		return nil, true, fmt.Errorf("lock file: %w", err)
	}

	token, err := generateSingleInstanceToken()
	if err != nil {
		_ = unlockSingleInstanceFile(lockFile)
		_ = lockFile.Close()
		return nil, true, fmt.Errorf("generate ipc token: %w", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = unlockSingleInstanceFile(lockFile)
		_ = lockFile.Close()
		return nil, true, fmt.Errorf("listen single-instance ipc: %w", err)
	}

	ep := singleInstanceEndpoint{
		PID:   os.Getpid(),
		Addr:  ln.Addr().String(),
		Token: token,
	}
	if err := writeSingleInstanceEndpoint(endpointPath, ep); err != nil {
		_ = ln.Close()
		_ = unlockSingleInstanceFile(lockFile)
		_ = lockFile.Close()
		return nil, true, fmt.Errorf("write single-instance ipc endpoint: %w", err)
	}

	g := &singleInstanceGuard{
		lockFile:     lockFile,
		endpointPath: endpointPath,
		listener:     ln,
		token:        token,
		doneCh:       make(chan struct{}),
	}
	go g.serveLoop()
	return g, true, nil
}

// SetWakeHandler registers the callback invoked when a secondary instance asks
// this primary instance to show/focus its window. If a wake request arrived
// before the handler was wired (during early startup), it is delivered immediately.
func (g *singleInstanceGuard) SetWakeHandler(fn func(singleInstanceWakeRequest)) {
	if g == nil {
		return
	}
	g.mu.Lock()
	g.wakeHandler = fn
	pending := g.pendingWake
	g.pendingWake = nil
	closed := g.closed
	g.mu.Unlock()

	if !closed && fn != nil && pending != nil {
		fn(*pending)
	}
}

// EndpointPath returns the IPC metadata file path (primarily for tests).
func (g *singleInstanceGuard) EndpointPath() string {
	if g == nil {
		return ""
	}
	return g.endpointPath
}

// Close shuts down the wakeup listener, removes the endpoint metadata file if it
// still belongs to this instance, and releases the OS-level exclusive lock.
func (g *singleInstanceGuard) Close() {
	if g == nil {
		return
	}
	g.closeOnce.Do(func() {
		g.mu.Lock()
		g.closed = true
		g.wakeHandler = nil
		g.pendingWake = nil
		g.mu.Unlock()

		if g.listener != nil {
			_ = g.listener.Close()
		}
		if g.doneCh != nil {
			<-g.doneCh
		}
		removeSingleInstanceEndpointIfOwner(g.endpointPath, g.token)
		if g.lockFile != nil {
			_ = unlockSingleInstanceFile(g.lockFile)
			_ = g.lockFile.Close()
		}
	})
}

func (g *singleInstanceGuard) serveLoop() {
	defer close(g.doneCh)
	for {
		conn, err := g.listener.Accept()
		if err != nil {
			return
		}
		go g.handleConn(conn)
	}
}

func (g *singleInstanceGuard) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(singleInstanceIOGraceTimeout))

	limited := io.LimitReader(conn, singleInstanceMaxRequestBytes)
	line, err := bufio.NewReader(limited).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return
	}
	line = []byte(strings.TrimSpace(string(line)))
	if len(line) == 0 {
		return
	}

	var req singleInstanceWakeRequest
	if err := json.Unmarshal(line, &req); err != nil {
		writeWakeResponse(conn, false)
		return
	}
	if len(req.Token) == 0 || subtle.ConstantTimeCompare([]byte(req.Token), []byte(g.token)) != 1 {
		writeWakeResponse(conn, false)
		return
	}

	// Clear the secret token before exposing the request to any callback.
	req.Token = ""

	if req.Action == "" {
		if req.StartHidden {
			req.Action = "ping"
		} else {
			req.Action = "show"
		}
	}

	if req.Action == "show" && !req.StartHidden {
		g.mu.Lock()
		closed := g.closed
		handler := g.wakeHandler
		if !closed && handler == nil {
			reqCopy := req
			g.pendingWake = &reqCopy
		}
		g.mu.Unlock()

		if !closed && handler != nil {
			handler(req)
		}
	}

	writeWakeResponse(conn, true)
}

func writeWakeResponse(conn net.Conn, ok bool) {
	raw, err := json.Marshal(singleInstanceWakeResponse{OK: ok})
	if err != nil {
		return
	}
	raw = append(raw, '\n')
	_, _ = conn.Write(raw)
}

func notifyRunningSingleInstance(endpointPath string, req singleInstanceWakeRequest, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error

	for {
		ep, err := readSingleInstanceEndpoint(endpointPath)
		if err == nil && ep.Addr != "" && ep.Token != "" {
			if !req.StartHidden && ep.PID > 0 {
				allowForegroundForPID(ep.PID)
			}
			sendReq := req
			sendReq.Token = ep.Token
			if sendErr := sendSingleInstanceWakeRequest(ep.Addr, sendReq); sendErr == nil {
				return nil
			} else {
				lastErr = sendErr
			}
		} else if err != nil {
			lastErr = err
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			if lastErr == nil {
				lastErr = errors.New("running instance endpoint unavailable")
			}
			return lastErr
		}
		wait := 25 * time.Millisecond
		if remaining < wait {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		<-timer.C
	}
}

func sendSingleInstanceWakeRequest(addr string, req singleInstanceWakeRequest) error {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return fmt.Errorf("invalid ipc address: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("refusing non-loopback ipc host %q", host)
	}

	conn, err := net.DialTimeout("tcp", addr, singleInstanceDialTimeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(singleInstanceIOGraceTimeout))

	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if _, err := conn.Write(raw); err != nil {
		return err
	}

	line, err := bufio.NewReader(io.LimitReader(conn, 4096)).ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	var resp singleInstanceWakeResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(line))), &resp); err != nil {
		return fmt.Errorf("decode wakeup response: %w", err)
	}
	if !resp.OK {
		return errors.New("primary instance rejected wakeup request")
	}
	return nil
}

func generateSingleInstanceToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func writeSingleInstanceEndpoint(path string, ep singleInstanceEndpoint) error {
	raw, err := json.Marshal(ep)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".desktop-shell-ipc-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		// On Windows, transient antivirus/reader handles may block rename-over-existing;
		// fall back to direct write with restrictive permissions.
		if writeErr := os.WriteFile(path, raw, 0o600); writeErr != nil {
			return err
		}
		return nil
	}
	cleanupTmp = false
	return nil
}

func readSingleInstanceEndpoint(path string) (singleInstanceEndpoint, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return singleInstanceEndpoint{}, err
	}
	var ep singleInstanceEndpoint
	if err := json.Unmarshal(raw, &ep); err != nil {
		return singleInstanceEndpoint{}, err
	}
	return ep, nil
}

func removeSingleInstanceEndpointIfOwner(path, token string) {
	if path == "" || token == "" {
		return
	}
	ep, err := readSingleInstanceEndpoint(path)
	if err != nil {
		return
	}
	if subtle.ConstantTimeCompare([]byte(ep.Token), []byte(token)) == 1 {
		_ = os.Remove(path)
	}
}
