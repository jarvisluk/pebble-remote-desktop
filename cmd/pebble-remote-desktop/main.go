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
	"github.com/jarvisluk/pebble-kit/paths"
	"github.com/jarvisluk/pebble-kit/procutil"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
	"github.com/jarvisluk/pebble-remote-desktop/internal/datalock"
	"github.com/jarvisluk/pebble-remote-desktop/internal/server"
	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
	"github.com/jarvisluk/pebble-remote-desktop/ui"
)

var version = server.DefaultVersion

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
		procutil.HideWindowNoConsole(cmd)
	default:
		return
	}
	if err := cmd.Start(); err != nil {
		log.Printf("warning: failed to open browser at %s: %v", rawURL, err)
	}
}

type tcpNoDelayListener struct {
	net.Listener
}

func (l tcpNoDelayListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
		_ = tc.SetKeepAlive(true)
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
	}
	return conn, nil
}

// shouldPublishLocalSessionToken reports whether this process should write its
// per-process session token to <stateDir>/local-session.token.
//
// Secondary/eval processes started on a non-primary port while pointing at the
// default user dataDir must not overwrite the live primary daemon's token file.
// Processes using an isolated custom --data-dir may always publish there.
func shouldPublishLocalSessionToken(boundAddr, stateDir, defaultAddr, defaultDataDir string) bool {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return false
	}
	defaultDataDir = strings.TrimSpace(defaultDataDir)
	if defaultDataDir != "" && sameCleanDir(stateDir, defaultDataDir) {
		_, boundPort, err1 := net.SplitHostPort(strings.TrimSpace(boundAddr))
		_, defaultPort, err2 := net.SplitHostPort(strings.TrimSpace(defaultAddr))
		if err1 == nil && err2 == nil && boundPort != "" && defaultPort != "" && boundPort != defaultPort {
			return false
		}
	}
	return true
}

func sameCleanDir(a, b string) bool {
	ca := filepath.Clean(expandHome(a))
	cb := filepath.Clean(expandHome(b))
	if absA, err := filepath.Abs(ca); err == nil {
		ca = absA
	}
	if absB, err := filepath.Abs(cb); err == nil {
		cb = absB
	}
	if ea, err := filepath.EvalSymlinks(ca); err == nil {
		ca = ea
	}
	if eb, err := filepath.EvalSymlinks(cb); err == nil {
		cb = eb
	}
	return ca == cb
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "__perm-probe" {
		os.Exit(desktop.RunPermissionProbe(os.Stdout))
	}
	if len(os.Args) > 1 && os.Args[1] == "update" {
		os.Exit(runUpdateCLI(os.Args[2:]))
	}
	addr := flag.String("addr", strings.TrimPrefix(paths.DefaultLocalRemoteDesktopURL, "http://"), "HTTP listen address")
	dataDir := flag.String("data-dir", paths.PebbleRemoteDesktopDataDir(), "Directory for encrypted vault and mesh identity")
	pebbleDir := flag.String("pebble-dir", "", "Optional path to local Pebble-Bot state directory for shared Mesh identity and Vault sync")
	pebbleURL := flag.String("pebble-url", "", "Optional local Pebble host-daemon URL (default "+paths.DefaultLocalPebbleURL+" or PEBBLE_URL)")
	rendezvousURL := flag.String("rendezvous-url", strings.TrimSpace(os.Getenv("PEBBLE_RENDEZVOUS_URL")), "Optional Rendezvous server URL for cross-network Temporary Assistance pairing")
	linkPebble := flag.Bool("link-pebble", false, "Auto-detect local ~/.pebble or Pebble-Bot state for shared Mesh identity and Vault sync")
	openUI := flag.Bool("open", false, "Open the Pebble Remote Desktop web UI in the default browser")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("pebble-remote-desktop %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}

	server.ConfigureDefaultMemoryTuning()

	stateDir := expandHome(*dataDir)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		log.Fatalf("create data dir %q: %v", stateDir, err)
	}

	// Acquire the exclusive OS-level dataDir lock before opening any state files
	// or binding sockets. Wait briefly to absorb graceful restart handoff, then fail-closed.
	dirLock, err := datalock.Acquire(stateDir, datalock.Options{
		WaitTimeout: datalock.DefaultWaitTimeout,
		Label:       "daemon",
	})
	if err != nil {
		log.Fatalf("acquire dataDir lock %q: %v", stateDir, err)
	}
	defer func() { _ = dirLock.Close() }()

	if rolledBack, rbErr := update.CheckPendingRollback(""); rbErr != nil {
		log.Printf("warning: update rollback check failed: %v", rbErr)
	} else if rolledBack {
		log.Fatalf("previous update failed health verification; rolled back to backup binary and exiting for restart")
	}

	// Bind the listening socket before touching vault/token files so a
	// failing process exits cleanly without overwriting live state.
	rawLn, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen %s: %v", *addr, err)
	}
	ln := tcpNoDelayListener{Listener: rawLn}
	defer ln.Close()

	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		hostname = "localhost"
	}

	// Discover and optionally link same-device Pebble-Bot Mesh identity & Vault archive.
	sharedPebbleDir := expandHome(*pebbleDir)
	discoveredPebble := bridge.DiscoverLocalPebble("")
	if *linkPebble || sharedPebbleDir != "" {
		if sharedPebbleDir == "" && *linkPebble {
			sharedPebbleDir = discoveredPebble.PreferredStateDir
		}
		log.Printf(
			"pebble-link: detected=%v sharedDir=%q hasPebbleDir=%v hasAgentToken=%v hasBotHubVault=%v hasSharedArchive=%v",
			discoveredPebble.Detected || sharedPebbleDir != "",
			sharedPebbleDir,
			discoveredPebble.HasPebbleDir,
			discoveredPebble.HasAgentToken,
			discoveredPebble.HasBotHubVaultDir,
			discoveredPebble.HasSharedArchive,
		)
	} else if strings.TrimSpace(*pebbleURL) == "" && discoveredPebble.Detected {
		log.Printf(
			"pebble-link hint: detected local Pebble state (%q) while running standalone; restart with --link-pebble to share Pebble Mesh identity and Vault",
			discoveredPebble.PreferredStateDir,
		)
	}

	// Load or create post-quantum mesh identity for vault record signing & node ID.
	nodeID := hostname
	idPath := bridge.SharedIdentityPath(stateDir, sharedPebbleDir)
	meshID, idErr := bridge.LoadOrCreateIdentityAt(idPath)
	if idErr != nil {
		log.Printf("warning: mesh identity unavailable (%v); continuing with hostname nodeId", idErr)
	} else if meshID != nil && !meshID.PeerID.IsZero() {
		nodeID = meshID.PeerID.ShortString()
		if sharedPebbleDir != "" {
			log.Printf("pebble-link: using shared mesh identity at %s (node=%s)", idPath, nodeID)
		}
	}

	// Initialize encrypted Vault service backed by local JSON store.
	vaultStore, err := bridge.NewFileVaultStore(filepath.Join(stateDir, "vault-store.json"))
	if err != nil {
		log.Fatalf("init vault store: %v", err)
	}
	vaultSvc, err := vault.NewService(vault.ServiceOptions{
		StateDir:           stateDir,
		Store:              vaultStore,
		IdentityProvider:   func() *mesh.Identity { return meshID },
		HostIDProvider:     func() string { return hostname },
		RequireRuntimeLock: true,
	})
	if err != nil {
		log.Fatalf("init vault service: %v", err)
	}
	defer vaultSvc.Close()

	// Initialize desktop capture/input engine and zero-clipboard autofill bridge.
	if recovered, rErr := desktop.RecoverStaleCurtain(context.Background()); rErr != nil {
		log.Printf("curtain recovery warning: %v", rErr)
	} else if recovered {
		log.Printf("curtain: restored display brightness after prior abnormal exit")
	}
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

	var pebbleClient *bridge.PebbleDaemonClient
	if *linkPebble || strings.TrimSpace(*pebbleURL) != "" {
		pebbleClient = bridge.NewPebbleDaemonClient(bridge.PebbleDaemonConfig{
			BaseURL: strings.TrimSpace(*pebbleURL),
		})
		pebbleClient.WarmMeshPeersCache(context.Background())
		log.Printf("pebble-link: host-daemon client configured (url=%s hasToken=%v)", pebbleClient.BaseURL(), pebbleClient.HasToken())
	}



	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := server.New(server.Config{
		Version:             version,
		NodeID:              nodeID,
		Hostname:            hostname,
		DataDir:             stateDir,
		ListenAddr:          ln.Addr().String(),
		Desktop:             desktopEngine,
		Vault:               vaultSvc,
		VaultStore:          vaultStore,
		Autofill:            autofillEngine,
		Prober:              prober,
		Audit:               auditSink,
		PebbleClient:        pebbleClient,
		LocalPebbleDetected: discoveredPebble.Detected,
		MeshIdentity:        meshID,
		UI:                  ui.Assets,
		RendezvousURL:       strings.TrimSpace(*rendezvousURL),
		OnRestart: func(req update.RestartRequest) {
			log.Printf("auto-update applied (%s -> %s); initiating graceful shutdown for restart", version, req.Version)
			go func() {
				time.Sleep(150 * time.Millisecond)
				stop()
			}()
		},
	})
	defer srv.Close()
	defaultAddr := strings.TrimPrefix(paths.DefaultLocalRemoteDesktopURL, "http://")
	defaultDataDir := paths.PebbleRemoteDesktopDataDir()
	if shouldPublishLocalSessionToken(ln.Addr().String(), stateDir, defaultAddr, defaultDataDir) {
		if err := srv.PublishLocalSessionToken(); err != nil {
			log.Printf("warning: failed to publish local session token: %v", err)
		}
	} else {
		log.Printf("local-session.token: skipping publish for non-primary listener %s in default data dir %s", ln.Addr().String(), stateDir)
	}
	srv.StartDaemonEventSync()
	update.ConfirmHealthy("")

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	uiURL := "http://" + ln.Addr().String()
	log.Printf("pebble-remote-desktop %s listening on %s (node=%s, data=%s)", version, uiURL, nodeID, stateDir)

	lanAdv, advErr := srv.StartLANAdvertiser()
	if advErr != nil {
		log.Printf("warning: LAN mDNS advertiser unavailable: %v", advErr)
	} else if lanAdv != nil {
		defer func() { _ = lanAdv.Close() }()
		log.Printf("mdns: advertising _pebble-remote._tcp + _pebble-desktop._tcp on LAN (name=%s)", mesh.CleanDisplayHostname(hostname))
	}

	if *openUI {
		go func() {
			time.Sleep(150 * time.Millisecond)
			openBrowser(uiURL)
		}()
	}

	// Start lightweight periodic archive sync when linked to a local Pebble-Bot shared archive.
	var archiveSyncDone <-chan struct{}
	if *linkPebble || sharedPebbleDir != "" {
		archivePath := ""
		if sharedPebbleDir != "" {
			cand := filepath.Join(sharedPebbleDir, bridge.DefaultSharedArchiveName)
			if st, statErr := os.Stat(cand); statErr == nil && !st.IsDir() {
				archivePath = cand
			}
		}
		if archivePath == "" && discoveredPebble.HasSharedArchive {
			archivePath = discoveredPebble.SharedArchivePath
		}
		if archivePath != "" {
			done, syncErr := bridge.StartPeriodicArchiveSync(ctx, bridge.ArchiveSyncOptions{
				Vault:       vaultSvc,
				ArchivePath: archivePath,
				Passphrase:  os.Getenv("PEBBLE_VAULT_SYNC_PASSPHRASE"),
				Interval:    bridge.DefaultArchiveSyncInterval,
				OnSync: func(stats bridge.VaultSyncStats, err error) {
					if err != nil {
						log.Printf("pebble-link: archive sync warning (%s): %v", archivePath, err)
						return
					}
					if stats.PulledItems > 0 || stats.PushedItems > 0 || stats.ArchiveUpdated {
						log.Printf("pebble-link: archive sync ok (pulled=%d pushed=%d archiveUpdated=%v)", stats.PulledItems, stats.PushedItems, stats.ArchiveUpdated)
					}
				},
			})
			if syncErr != nil {
				log.Printf("pebble-link: periodic archive sync disabled: %v", syncErr)
			} else {
				archiveSyncDone = done
				log.Printf("pebble-link: periodic archive sync enabled (%s)", archivePath)
			}
		}
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("http serve: %v", err)
	}
	if err := srv.FlushPeers(); err != nil {
		log.Printf("flush peers warning: %v", err)
	}
	if archiveSyncDone != nil {
		<-archiveSyncDone
	}
}
