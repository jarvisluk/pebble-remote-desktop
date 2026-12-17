//go:build wails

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
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
	"github.com/jarvisluk/pebble-remote-desktop/internal/server"
	"github.com/jarvisluk/pebble-remote-desktop/ui"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	log.SetFlags(log.Ltime | log.Lmsgprefix)
	addr := flag.String("addr", defaultListenAddr, "Local HTTP listen address for embedded daemon")
	dataDir := flag.String("data-dir", defaultDataDir(), "Directory for encrypted vault and mesh identity")
	pebbleDir := flag.String("pebble-dir", "", "Optional path to local Pebble-Bot state directory")
	pebbleURL := flag.String("pebble-url", "", "Optional local Pebble host-daemon URL")
	linkPebble := flag.Bool("link-pebble", false, "Auto-detect local Pebble state for shared Mesh identity and Vault sync")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("pebble-remote-desktop-wails %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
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

	sharedPebbleDir := expandHome(*pebbleDir)
	if *linkPebble && sharedPebbleDir == "" {
		sharedPebbleDir = bridge.DiscoverLocalPebble("").PreferredStateDir
	}

	nodeID := hostname
	idPath := bridge.SharedIdentityPath(stateDir, sharedPebbleDir)
	meshID, idErr := bridge.LoadOrCreateIdentityAt(idPath)
	if idErr == nil && meshID != nil && !meshID.PeerID.IsZero() {
		nodeID = meshID.PeerID.ShortString()
	}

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

	desktopEngine := desktop.NewEngine()
	defer desktopEngine.Close()

	prober := bridge.NewDesktopContextProber(nodeID)
	prober.StateDir = filepath.Join(stateDir, "ax-sessions")
	injector := bridge.NewDesktopKeystrokeInjector(desktopEngine)
	secrets := bridge.NewVaultSecretProvider(vaultSvc)
	auditSink := bridge.NewRingAuditSink(256)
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
	}

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen %s: %v", *addr, err)
	}
	defer ln.Close()

	srv := server.New(server.Config{
		Version:      version,
		NodeID:       nodeID,
		Hostname:     hostname,
		DataDir:      stateDir,
		ListenAddr:   ln.Addr().String(),
		Desktop:      desktopEngine,
		Vault:        vaultSvc,
		Autofill:     autofillEngine,
		Prober:       prober,
		Audit:        auditSink,
		PebbleClient: pebbleClient,
		UI:           ui.Assets,
	})

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("embedded daemon stopped: %v", err)
		}
	}()

	uiURL := "http://" + ln.Addr().String()
	log.Printf("pebble-remote-desktop-wails %s serving %s (node=%s)", version, uiURL, nodeID)

	lanAdv, advErr := srv.StartLANAdvertiser()
	if advErr != nil {
		log.Printf("warning: LAN mDNS advertiser unavailable: %v", advErr)
	} else if lanAdv != nil {
		defer func() { _ = lanAdv.Close() }()
	}

	app := application.New(application.Options{
		Name:        desktopAppName,
		Description: "Pebble Remote Desktop",
		Assets: application.AssetOptions{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				setShellSecurityHeaders(w, r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".html"))
				srv.Handler().ServeHTTP(w, r)
			}),
			DisableLogging: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		OnShutdown: func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = httpServer.Shutdown(shutdownCtx)
		},
	})

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            desktopAppName,
		Width:            defaultWindowWidth,
		Height:           defaultWindowHeight,
		MinWidth:         minWindowWidth,
		MinHeight:        minWindowHeight,
		BackgroundColour: application.NewRGB(255, 255, 255),
		URL:              uiURL,
		JS:               "if(/Mac/.test(navigator.platform)){window.__pebbleDesktopShell=true;document.documentElement.classList.add('mac-app');}",
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
			WebviewPreferences: application.MacWebviewPreferences{
				FullscreenEnabled: application.Enabled,
			},
		},
	})

	win.RegisterHook(events.Mac.WindowDidOrderOnScreen, func(*application.WindowEvent) {
		configureMacWindow(win.NativeWindow())
	})
	win.RegisterHook(events.Mac.WebViewDidFinishNavigation, func(*application.WindowEvent) {
		configureMacWindow(win.NativeWindow())
	})
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		win.Hide()
		e.Cancel()
	})
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		win.Show()
	})

	tray := app.SystemTray.New()
	menu := app.NewMenu()
	menu.Add("Open Pebble Remote Desktop").OnClick(func(*application.Context) {
		win.Show()
		win.Focus()
	})
	menu.Add("Open Data Folder").OnClick(func(*application.Context) {
		_ = app.Browser.OpenFile(stateDir)
	})
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) {
		app.Quit()
	})
	tray.SetMenu(menu)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
