package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/paths"
	"github.com/jarvisluk/pebble-remote-desktop/internal/datalock"
	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
)

func runUpdateCLI(args []string) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	defaultAddr := strings.TrimPrefix(paths.DefaultLocalRemoteDesktopURL, "http://")
	addr := fs.String("addr", defaultAddr, "Running daemon HTTP address for live update API proxy")
	dataDir := fs.String("data-dir", paths.PebbleRemoteDesktopDataDir(), "Directory for state and update config")
	channel := fs.String("channel", "", "Override update channel (stable or prerelease)")
	manifestURL := fs.String("manifest-url", "", "Override update manifest URL")
	asJSON := fs.Bool("json", false, "Emit JSON output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	addrExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "addr" {
			addrExplicit = true
		}
	})

	sub := "status"
	if fs.NArg() > 0 {
		sub = fs.Arg(0)
	}
	switch sub {
	case "status", "check", "apply":
	default:
		fmt.Fprintf(os.Stderr, "unknown update subcommand %q (expected status, check, or apply)\n", sub)
		return 2
	}

	stateDir := expandHome(*dataDir)
	printStatus := func(st update.Status) {
		if *asJSON {
			b, _ := json.MarshalIndent(st, "", "  ")
			fmt.Println(string(b))
			return
		}
		fmt.Printf("version=%s state=%s hasUpdate=%v channel=%s\n", st.CurrentVersion, st.State, st.HasUpdate, st.Config.Channel)
		if st.Latest != nil {
			fmt.Printf("latest=%s build=%d url=%s\n", st.Latest.Version, st.Latest.Build, st.Latest.EffectiveURL())
		}
		if st.Error != "" {
			fmt.Printf("error=%s (%s)\n", st.Error, st.ErrorCode)
		}
	}

	daemonLocked := datalock.IsLocked(stateDir)
	if daemonLocked || addrExplicit {
		code, handled, err := runUpdateViaDaemonAPI(normalizeUpdateDaemonBaseURL(*addr), stateDir, sub, *channel, printStatus)
		if handled {
			if err != nil {
				fmt.Fprintf(os.Stderr, "update %s failed: %v\n", sub, err)
			}
			return code
		}
		if sub == "apply" {
			if daemonLocked {
				fmt.Fprintf(os.Stderr, "update apply refused: daemon holds lock on %q but HTTP API at %s is unreachable (%v); pass --addr pointing to the live daemon or stop it first\n", stateDir, *addr, err)
			} else {
				fmt.Fprintf(os.Stderr, "update apply failed: daemon HTTP API at %s is unreachable (%v)\n", *addr, err)
			}
			return 1
		}
		if addrExplicit {
			fmt.Fprintf(os.Stderr, "update %s failed: daemon HTTP API at %s is unreachable (%v)\n", sub, *addr, err)
			return 1
		}
	}

	return runUpdateOffline(stateDir, sub, *channel, *manifestURL, printStatus)
}

func normalizeUpdateDaemonBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return paths.DefaultLocalRemoteDesktopURL
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return strings.TrimRight(s, "/")
	}
	if strings.HasPrefix(s, ":") {
		s = "127.0.0.1" + s
	} else if strings.HasPrefix(s, "0.0.0.0:") {
		s = "127.0.0.1:" + strings.TrimPrefix(s, "0.0.0.0:")
	} else if strings.HasPrefix(s, "[::]:") {
		s = "127.0.0.1:" + strings.TrimPrefix(s, "[::]:")
	}
	return "http://" + strings.TrimRight(s, "/")
}

func readLocalSessionTokenForCLI(stateDir string) string {
	if strings.TrimSpace(stateDir) == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(stateDir, "local-session.token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func runUpdateViaDaemonAPI(baseURL, stateDir, sub, channel string, printStatus func(update.Status)) (exitCode int, handled bool, err error) {
	token := readLocalSessionTokenForCLI(stateDir)
	client := &http.Client{Timeout: 30 * time.Second}

	doRequest := func(ctx context.Context, method, path string, body any) (update.Status, int, error) {
		var rdr io.Reader
		if body != nil {
			b, mErr := json.Marshal(body)
			if mErr != nil {
				return update.Status{}, 0, mErr
			}
			rdr = bytes.NewReader(b)
		}
		req, rErr := http.NewRequestWithContext(ctx, method, baseURL+path, rdr)
		if rErr != nil {
			return update.Status{}, 0, rErr
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("X-Pebble-Local-Token", token)
		}
		resp, dErr := client.Do(req)
		if dErr != nil {
			return update.Status{}, 0, dErr
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		if resp.StatusCode >= 400 {
			var errPayload struct {
				Error string `json:"error"`
				Code  string `json:"code"`
			}
			_ = json.Unmarshal(raw, &errPayload)
			msg := strings.TrimSpace(errPayload.Error)
			if msg == "" {
				msg = strings.TrimSpace(string(raw))
			}
			return update.Status{}, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
		}
		var st update.Status
		if uErr := json.Unmarshal(raw, &st); uErr != nil {
			return update.Status{}, resp.StatusCode, fmt.Errorf("decode daemon update response: %w", uErr)
		}
		return st, resp.StatusCode, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	switch sub {
	case "status":
		st, statusCode, reqErr := doRequest(ctx, http.MethodGet, "/api/update/status", nil)
		if reqErr != nil {
			if statusCode == 0 {
				return 1, false, reqErr
			}
			return 1, true, reqErr
		}
		printStatus(st)
		return 0, true, nil

	case "check":
		st, statusCode, reqErr := doRequest(ctx, http.MethodPost, "/api/update/check", map[string]any{"channel": channel})
		if reqErr != nil {
			if statusCode == 0 {
				return 1, false, reqErr
			}
			return 1, true, reqErr
		}
		printStatus(st)
		if st.State == update.StateError {
			return 1, true, nil
		}
		return 0, true, nil

	case "apply":
		st, statusCode, reqErr := doRequest(ctx, http.MethodPost, "/api/update/check", map[string]any{"channel": channel})
		if reqErr != nil {
			if statusCode == 0 {
				return 1, false, reqErr
			}
			return 1, true, reqErr
		}
		if !st.HasUpdate {
			printStatus(st)
			return 0, true, nil
		}
		applyCtx, applyCancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer applyCancel()
		st, _, reqErr = doRequest(applyCtx, http.MethodPost, "/api/update/apply", update.ApplyOptions{Channel: channel})
		if reqErr != nil {
			return 1, true, reqErr
		}
		printStatus(st)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for update.IsApplyingState(st.State) {
			select {
			case <-applyCtx.Done():
				return 1, true, applyCtx.Err()
			case <-ticker.C:
			}
			next, nextStatus, pollErr := doRequest(applyCtx, http.MethodGet, "/api/update/status", nil)
			if pollErr != nil {
				if nextStatus == 0 {
					// Daemon closed connection to restart into the newly swapped binary.
					st.State = update.StatePendingRestart
					break
				}
				return 1, true, pollErr
			}
			st = next
		}
		printStatus(st)
		if st.State == update.StateError {
			return 1, true, nil
		}
		return 0, true, nil
	}
	return 2, true, errors.New("unsupported subcommand")
}

func runUpdateOffline(stateDir, sub, channel, manifestURL string, printStatus func(update.Status)) int {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	switch sub {
	case "status":
		mgr := update.NewManager(update.Options{
			StateDir:       stateDir,
			CurrentVersion: version,
			ManifestURL:    manifestURL,
			ReadOnly:       true,
		})
		defer mgr.Close()
		printStatus(mgr.Status())
		return 0

	case "check":
		mgr := update.NewManager(update.Options{
			StateDir:       stateDir,
			CurrentVersion: version,
			ManifestURL:    manifestURL,
			ReadOnly:       true,
		})
		defer mgr.Close()
		st := mgr.CheckNow(ctx, channel, "")
		printStatus(st)
		if st.State == update.StateError {
			return 1
		}
		return 0

	case "apply":
		dirLock, err := datalock.TryAcquire(stateDir, "update-cli")
		if err != nil {
			fmt.Fprintf(os.Stderr, "update apply refused: %v\n", err)
			return 1
		}
		defer func() { _ = dirLock.Close() }()

		mgr := update.NewManager(update.Options{
			StateDir:       stateDir,
			CurrentVersion: version,
			ManifestURL:    manifestURL,
		})
		defer mgr.Close()

		st := mgr.CheckNow(ctx, channel, "")
		if !st.HasUpdate {
			printStatus(st)
			return 0
		}
		applyCtx, applyCancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer applyCancel()
		st, err = mgr.StartApply(applyCtx, update.ApplyOptions{Channel: channel})
		if err != nil {
			fmt.Fprintf(os.Stderr, "update apply failed: %v\n", err)
			return 1
		}
		printStatus(st)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for update.IsApplyingState(st.State) {
			select {
			case <-applyCtx.Done():
				fmt.Fprintf(os.Stderr, "update apply timed out: %v\n", applyCtx.Err())
				return 1
			case <-ticker.C:
			}
			st = mgr.Status()
		}
		printStatus(st)
		if st.State == update.StateError {
			return 1
		}
		return 0
	default:
		return 2
	}
}
