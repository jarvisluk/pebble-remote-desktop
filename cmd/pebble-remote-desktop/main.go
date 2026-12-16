package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
	"github.com/jarvisluk/pebble-remote-desktop/internal/server"
	"github.com/jarvisluk/pebble-remote-desktop/ui"
)

var version = server.DefaultVersion

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ".pebble-remote-desktop"
	}
	return filepath.Join(home, ".pebble-remote-desktop")
}

func expandHome(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func openBrowser(rawURL string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/open", rawURL)
	case "linux":
		cmd = exec.Command("xdg-open", rawURL)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", rawURL)
	default:
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("warning: failed to open browser at %s: %v", rawURL, err)
	}
}

func main() {
	addr := flag.String("addr", "127.0.0.1:7890", "HTTP listen address")
	dataDir := flag.String("data-dir", defaultDataDir(), "Directory for encrypted vault and mesh identity")
	openUI := flag.Bool("open", false, "Open the Pebble Remote Desktop web UI in the default browser")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("pebble-remote-desktop %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}

	stateDir := expandHome(*dataDir)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		log.Fatalf("create data dir %q: %v", stateDir, err)
	}

	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		hostname = "localhost"
	}

	// Load or create post-quantum mesh identity for vault record signing & node ID.
	nodeID := hostname
	idPath := filepath.Join(stateDir, mesh.DefaultIdentityFile)
	meshID, idErr := mesh.LoadOrCreateIdentity(idPath)
	if idErr != nil {
		log.Printf("warning: mesh identity unavailable (%v); continuing with hostname nodeId", idErr)
	} else if meshID != nil && !meshID.PeerID.IsZero() {
		nodeID = meshID.PeerID.ShortString()
	}

	// Initialize encrypted Vault service backed by local JSON store.
	vaultStore, err := bridge.NewFileVaultStore(filepath.Join(stateDir, "vault-store.json"))
	if err != nil {
		log.Fatalf("init vault store: %v", err)
	}
	vaultSvc, err := vault.NewService(vault.ServiceOptions{
		StateDir:         stateDir,
		Store:            vaultStore,
		IdentityProvider: func() *mesh.Identity { return meshID },
		HostIDProvider:   func() string { return hostname },
	})
	if err != nil {
		log.Fatalf("init vault service: %v", err)
	}
	defer vaultSvc.Close()

	// Initialize desktop capture/input engine and zero-clipboard autofill bridge.
	desktopEngine := desktop.NewEngine()
	defer desktopEngine.Close()

	prober := bridge.NewDesktopContextProber(nodeID)
	prober.StateDir = filepath.Join(stateDir, "ax-sessions")
	injector := bridge.NewDesktopKeystrokeInjector(desktopEngine)
	secrets := bridge.NewVaultSecretProvider(vaultSvc)
	auditSink := bridge.NewRingAuditSink(256)

	// Fail-closed by default: RequireSecureField defaults to true in autofill.NewEngine.
	autofillEngine := autofill.NewEngine(autofill.EngineConfig{
		Prober:   prober,
		Secrets:  secrets,
		Injector: injector,
		Audit:    auditSink,
	})

	srv := server.New(server.Config{
		Version:  version,
		NodeID:   nodeID,
		Hostname: hostname,
		Desktop:  desktopEngine,
		Vault:    vaultSvc,
		Autofill: autofillEngine,
		Prober:   prober,
		Audit:    auditSink,
		UI:       ui.Assets,
	})

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen %s: %v", *addr, err)
	}

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	uiURL := "http://" + ln.Addr().String()
	log.Printf("pebble-remote-desktop %s listening on %s (node=%s, data=%s)", version, uiURL, nodeID, stateDir)

	if *openUI {
		go func() {
			time.Sleep(150 * time.Millisecond)
			openBrowser(uiURL)
		}()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("http serve: %v", err)
	}
}
