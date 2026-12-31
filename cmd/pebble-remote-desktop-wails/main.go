//go:build wails

package main

import (
	"context"
	_ "embed"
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
	"sync/atomic"
	"time"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/desktop"
	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
	"github.com/jarvisluk/pebble-remote-desktop/internal/datalock"
	"github.com/jarvisluk/pebble-remote-desktop/internal/server"
	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
	"github.com/jarvisluk/pebble-remote-desktop/ui"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed assets/app_icon.png
var appIcon []byte

//go:embed assets/tray_mac_template.png
var trayMacTemplateIcon []byte

//go:embed assets/tray_color.png
var trayColorIcon []byte

type wailsWindowHandle struct {
	win *application.WebviewWindow
}

func (h wailsWindowHandle) ID() uint { return h.win.ID() }
func (h wailsWindowHandle) Show() {
	h.win.UnMinimise()
	h.win.Show()
}
func (h wailsWindowHandle) Hide()  { h.win.Hide() }
func (h wailsWindowHandle) Focus() { h.win.Focus() }
func (h wailsWindowHandle) Close() { h.win.Close() }

func buildApplicationOptions(handler http.Handler, onShutdown func()) application.Options {
	return application.Options{
		Name:        desktopAppName,
		Description: "Pebble Remote Desktop",
		Icon:        appIcon,
		Assets: application.AssetOptions{
			Handler:        handler,
			DisableLogging: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		OnShutdown: onShutdown,
	}
}

func buildWindowOptions(uiURL, goos string) application.WebviewWindowOptions {
	opts, _ := buildWindowOptionsWithState(uiURL, goos, nil, nil)
	return opts
}

func buildWindowOptionsWithState(
	uiURL, goos string,
	saved *windowState,
	screens []*application.Screen,
) (application.WebviewWindowOptions, bool) {
	cfg := windowShellConfigForOS(goos)
	workAreas := make([]screenWorkArea, 0, len(screens))
	for i, s := range screens {
		if s == nil {
			continue
		}
		workAreas = append(workAreas, screenWorkArea{
			Index: i,
			WorkArea: windowRect{
				X:      s.WorkArea.X,
				Y:      s.WorkArea.Y,
				Width:  s.WorkArea.Width,
				Height: s.WorkArea.Height,
			},
			IsPrimary: s.IsPrimary,
		})
	}
	placement := resolveWindowPlacement(saved, workAreas)

	opts := application.WebviewWindowOptions{
		Title:                desktopAppName,
		Width:                placement.Width,
		Height:               placement.Height,
		MinWidth:             minWindowWidth,
		MinHeight:            minWindowHeight,
		InitialPosition:      application.WindowCentered,
		StartState:           application.WindowStateNormal,
		Frameless:            cfg.Frameless,
		AllowSimpleEventEmit: cfg.AllowSimpleEventEmit,
		BackgroundColour:     application.NewRGB(cfg.BackgroundRGB[0], cfg.BackgroundRGB[1], cfg.BackgroundRGB[2]),
		URL:                  uiURL,
		JS:                   cfg.InitJS,
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
			WebviewPreferences: application.MacWebviewPreferences{
				FullscreenEnabled: application.Enabled,
			},
		},
		Windows: application.WindowsWindow{
			Theme:                             application.SystemDefault,
			DisableFramelessWindowDecorations: cfg.DisableFramelessWindowDecorations,
			NonClientRegionSupport:            cfg.NonClientRegionSupport,
		},
	}
	if placement.ScreenIndex >= 0 && placement.ScreenIndex < len(screens) {
		opts.Screen = screens[placement.ScreenIndex]
	}
	if placement.HasPosition {
		opts.InitialPosition = application.WindowXY
		opts.X = placement.X
		opts.Y = placement.Y
	}
	// On Windows and macOS, Wails v3 applies StartState (maximise) BEFORE
	// setPosition/center during run(), which can move or break a maximized window.
	// Keep StartState=WindowStateNormal and defer Maximise() to the first
	// WindowShow event so normal bounds and target monitor are placed first.
	// On Linux, Wails applies screen placement before StartState.
	deferMaximise := false
	if placement.Maximised {
		if goos == "linux" {
			opts.StartState = application.WindowStateMaximised
		} else {
			deferMaximise = true
		}
	}
	return opts, deferMaximise
}

func captureLiveWindowState(win *application.WebviewWindow, store *windowStateStore, flush bool) {
	if win == nil || store == nil {
		return
	}
	b := win.Bounds()
	store.RecordSnapshot(
		windowRect{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height},
		win.IsMaximised(),
		win.IsMinimised(),
		win.IsFullscreen(),
	)
	if flush {
		_ = store.Flush()
	} else {
		store.ScheduleFlush(400 * time.Millisecond)
	}
}

func bindWindowHooks(
	win *application.WebviewWindow,
	hibernator *windowHibernateController,
	winState *windowStateStore,
	deferMaximise bool,
	goos string,
) {
	if win == nil {
		return
	}
	var pendingMaximise atomic.Bool
	if deferMaximise {
		pendingMaximise.Store(true)
	}
	if goos == "darwin" {
		win.RegisterHook(events.Mac.WindowDidOrderOnScreen, func(*application.WindowEvent) {
			configureMacWindow(win.NativeWindow())
		})
		win.RegisterHook(events.Mac.WebViewDidFinishNavigation, func(*application.WindowEvent) {
			configureMacWindow(win.NativeWindow())
		})
	}
	if goos == "windows" {
		syncWinShellState := func() {
			win.ExecJS(fmt.Sprintf(
				"window.__pebbleWinShell=true;document.documentElement.classList.add('win-app');document.documentElement.classList.toggle('win-maximized',%t);",
				win.IsMaximised(),
			))
		}
		win.RegisterHook(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
			syncWinShellState()
		})
		win.RegisterHook(events.Windows.WindowMaximise, func(*application.WindowEvent) {
			win.ExecJS("document.documentElement.classList.toggle('win-maximized',true);")
		})
		win.RegisterHook(events.Windows.WindowUnMaximise, func(*application.WindowEvent) {
			win.ExecJS("document.documentElement.classList.toggle('win-maximized',false);")
		})
		win.RegisterHook(events.Windows.WindowRestore, func(*application.WindowEvent) {
			win.ExecJS("document.documentElement.classList.toggle('win-maximized',false);")
		})
	}
	if winState != nil {
		if deferMaximise {
			win.RegisterHook(events.Common.WindowShow, func(*application.WindowEvent) {
				if pendingMaximise.CompareAndSwap(true, false) {
					if !win.IsMaximised() {
						win.Maximise()
					}
					winState.RecordMaximised(true)
				}
			})
		}
		win.RegisterHook(events.Common.WindowDidMove, func(*application.WindowEvent) {
			if pendingMaximise.Load() {
				return
			}
			captureLiveWindowState(win, winState, false)
		})
		win.RegisterHook(events.Common.WindowDidResize, func(*application.WindowEvent) {
			if pendingMaximise.Load() {
				return
			}
			captureLiveWindowState(win, winState, false)
		})
		win.RegisterHook(events.Common.WindowMaximise, func(*application.WindowEvent) {
			if pendingMaximise.Load() {
				return
			}
			winState.RecordMaximised(true)
			_ = winState.Flush()
		})
		win.RegisterHook(events.Common.WindowUnMaximise, func(*application.WindowEvent) {
			if pendingMaximise.Load() {
				return
			}
			captureLiveWindowState(win, winState, true)
		})
		win.RegisterHook(events.Common.WindowRestore, func(*application.WindowEvent) {
			if pendingMaximise.Load() {
				return
			}
			captureLiveWindowState(win, winState, true)
		})
	}
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if winState != nil && (hibernator == nil || (!hibernator.IsDestroying(win.ID()) && !hibernator.IsHidden())) {
			captureLiveWindowState(win, winState, true)
		}
		if hibernator != nil && hibernator.ShouldInterceptClose(win.ID()) {
			win.Hide()
			e.Cancel()
		}
	})
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "__perm-probe" {
		os.Exit(desktop.RunPermissionProbe(os.Stdout))
	}
	log.SetFlags(log.Ltime | log.Lmsgprefix)
	addr := flag.String("addr", defaultListenAddr, "Local HTTP listen address for embedded daemon")
	dataDir := flag.String("data-dir", defaultDataDir(), "Directory for encrypted vault and mesh identity")
	pebbleDir := flag.String("pebble-dir", "", "Optional path to local Pebble-Bot state directory")
	pebbleURL := flag.String("pebble-url", "", "Optional local Pebble host-daemon URL")
	rendezvousURL := flag.String("rendezvous-url", strings.TrimSpace(os.Getenv("PEBBLE_RENDEZVOUS_URL")), "Optional Rendezvous server URL for cross-network Temporary Assistance pairing")
	linkPebble := flag.Bool("link-pebble", false, "Auto-detect local Pebble state for shared Mesh identity and Vault sync")
	background := flag.Bool("background", false, "Start hidden in the system tray without opening the main window")
	hidden := flag.Bool("hidden", false, "Alias for --background")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	startHidden := *background || *hidden || os.Getenv("PEBBLE_START_HIDDEN") == "1"

	if *showVersion {
		fmt.Printf("pebble-remote-desktop-wails %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}

	server.ConfigureDefaultMemoryTuning()

	stateDir := expandHome(*dataDir)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		log.Fatalf("create data dir %q: %v", stateDir, err)
	}

	instanceGuard, isPrimary, instErr := acquireSingleInstance(stateDir, singleInstanceOptions{
		StartHidden: startHidden,
		Args:        os.Args[1:],
	})
	if !isPrimary {
		if instErr != nil {
			log.Printf("another Pebble Remote Desktop instance is already running (wakeup warning: %v); exiting", instErr)
		} else {
			log.Printf("another Pebble Remote Desktop instance is already running; activated existing window and exiting")
		}
		return
	}
	if instErr != nil {
		log.Printf("warning: single-instance guard unavailable (%v); continuing", instErr)
	} else if instanceGuard != nil {
		defer instanceGuard.Close()
	}

	// Acquire the exclusive OS-level dataDir lock before opening Vault/Mesh state or
	// binding HTTP sockets so Wails never runs a second embedded daemon on the same dataDir.
	dirLock, lockErr := datalock.Acquire(stateDir, datalock.Options{
		WaitTimeout: datalock.DefaultWaitTimeout,
		Label:       "wails",
	})
	if lockErr != nil {
		log.Fatalf("acquire dataDir lock %q: %v", stateDir, lockErr)
	}
	defer func() { _ = dirLock.Close() }()

	if rolledBack, rbErr := update.CheckPendingRollback(""); rbErr != nil {
		log.Printf("warning: update rollback check failed: %v", rbErr)
	} else if rolledBack {
		log.Fatalf("previous update failed health verification; rolled back to backup binary and exiting for restart")
	}

	boundPrimary := true
	ln, err := net.Listen("tcp", *addr)
	if err != nil && *addr == defaultListenAddr {
		boundPrimary = false
		ln, err = net.Listen("tcp", "0.0.0.0:0")
	}
	if err != nil {
		log.Fatalf("listen %s: %v", *addr, err)
	}
	defer ln.Close()

	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		hostname = "localhost"
	}

	discoveredPebble := bridge.DiscoverLocalPebble("")
	sharedPebbleDir := expandHome(*pebbleDir)
	if *linkPebble && sharedPebbleDir == "" {
		sharedPebbleDir = discoveredPebble.PreferredStateDir
	}
	if !*linkPebble && strings.TrimSpace(*pebbleURL) == "" && discoveredPebble.Detected {
		log.Printf(
			"pebble-link hint: detected local Pebble state (%q) while running standalone; restart with --link-pebble to share Pebble Mesh identity and Vault",
			discoveredPebble.PreferredStateDir,
		)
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

	var app *application.App
	var hibernator *windowHibernateController
	winState := newWindowStateStore(stateDir)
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
			log.Printf("auto-update ready (%s -> %s); quitting desktop shell for restart", version, req.Version)
			if app != nil {
				app.Quit()
			}
		},
		OnPairingRequest: func() {
			if hibernator != nil {
				hibernator.ShowWindow()
			}
		},
	})
	if boundPrimary {
		if err := srv.PublishLocalSessionToken(); err != nil {
			log.Printf("warning: failed to publish local session token: %v", err)
		}
	}
	srv.StartDaemonEventSync()
	update.ConfirmHealthy("")

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("embedded daemon stopped: %v", err)
		}
	}()

	uiAddr := ln.Addr().String()
	if host, port, splitErr := net.SplitHostPort(uiAddr); splitErr == nil {
		if host == "" || host == "0.0.0.0" || host == "::" {
			uiAddr = net.JoinHostPort("127.0.0.1", port)
		}
	}
	uiURL := "http://" + uiAddr
	log.Printf("pebble-remote-desktop-wails %s serving %s (listen=%s, node=%s)", version, uiURL, ln.Addr().String(), nodeID)

	lanAdv, advErr := srv.StartLANAdvertiser()
	if advErr != nil {
		log.Printf("warning: LAN mDNS advertiser unavailable: %v", advErr)
	} else if lanAdv != nil {
		defer func() { _ = lanAdv.Close() }()
	}

	app = application.New(buildApplicationOptions(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			setShellSecurityHeaders(w, r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".html"))
			srv.Handler().ServeHTTP(w, r)
		}),
		func() {
			if hibernator != nil {
				if !hibernator.IsHidden() {
					if cur := hibernator.CurrentWindow(); cur != nil {
						if h, ok := cur.(wailsWindowHandle); ok {
							captureLiveWindowState(h.win, winState, true)
						}
					}
				}
				hibernator.Stop()
			}
			winState.Stop()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = httpServer.Shutdown(shutdownCtx)
			srv.Close()
			vaultSvc.Close()
			_ = ln.Close()
			_ = dirLock.Close()
			if instanceGuard != nil {
				instanceGuard.Close()
			}
		},
	))

	isWin := runtime.GOOS == "windows"
	trimIdle := func() {
		srv.TrimIdleMemory(true)
		trimProcessWorkingSet()
	}
	var nextWindowDeferMaximise atomic.Bool
	hibernator = newWindowHibernateController(
		startHidden,
		defaultHibernateDelayFromEnv(),
		func() managedWindow {
			var screens []*application.Screen
			if app != nil && app.Screen != nil {
				screens = app.Screen.GetAll()
			}
			winOpts, deferMax := buildWindowOptionsWithState(uiURL, runtime.GOOS, winState.Snapshot(), screens)
			nextWindowDeferMaximise.Store(deferMax)
			win := app.Window.NewWithOptions(winOpts)
			if win == nil {
				nextWindowDeferMaximise.Store(false)
				return nil
			}
			return wailsWindowHandle{win: win}
		},
		trimIdle,
	)

	// Register per-window hooks BEFORE Run() executes for every newly created
	// window (both initial launch and lazy recreations after tray hibernation).
	app.Window.OnCreate(func(w application.Window) {
		if win, ok := w.(*application.WebviewWindow); ok {
			deferMax := nextWindowDeferMaximise.Swap(false)
			bindWindowHooks(win, hibernator, winState, deferMax, runtime.GOOS)
		}
	})

	if isWin {
		currentWin := func() *application.WebviewWindow {
			cur := hibernator.CurrentWindow()
			if cur == nil {
				return nil
			}
			if h, ok := cur.(wailsWindowHandle); ok {
				return h.win
			}
			return nil
		}
		app.Event.On("pebble:win:minimize", func(*application.CustomEvent) {
			if w := currentWin(); w != nil {
				w.Minimise()
			}
		})
		app.Event.On("pebble:win:maximize", func(*application.CustomEvent) {
			if w := currentWin(); w != nil {
				w.ToggleMaximise()
			}
		})
		app.Event.On("pebble:win:close", func(*application.CustomEvent) {
			if w := currentWin(); w != nil {
				w.Close()
			}
		})
	}
	if runtime.GOOS == "darwin" {
		app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
			hibernator.ShowWindow()
		})
	}

	if instanceGuard != nil {
		instanceGuard.SetWakeHandler(func(req singleInstanceWakeRequest) {
			if !req.StartHidden && hibernator != nil {
				hibernator.ShowWindow()
			}
		})
	}

	if startHidden {
		// Do NOT create any WebView window on background startup so zero
		// WebView2 / WebKitWebProcess child processes are spawned.
		go trimIdle()
	} else {
		hibernator.ShowWindow()
	}

	tray := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayMacTemplateIcon)
	} else {
		tray.SetIcon(trayColorIcon)
	}
	if isWin {
		tray.OnDoubleClick(func() {
			hibernator.ShowWindow()
		})
	}
	trayCopy := trayStringsForLocale(detectTrayLocale())
	menu := app.NewMenu()
	menu.Add(trayCopy.Open).OnClick(func(*application.Context) {
		hibernator.ShowWindow()
	})
	menu.Add(trayCopy.DataDir).OnClick(func(*application.Context) {
		_ = app.Browser.OpenFile(stateDir)
	})
	menu.AddSeparator()
	autoPrefs := loadAutostartPrefs(stateDir)
	autoEnabled := isAutostartEnabled()
	var launchItem, hiddenItem *application.MenuItem
	launchItem = menu.AddCheckbox(trayCopy.LaunchAtLogin, autoEnabled)
	hiddenItem = menu.AddCheckbox(trayCopy.StartHidden, autoPrefs.StartWithoutWindow)
	launchItem.OnClick(func(*application.Context) {
		next := launchItem.Checked()
		if err := setAutostartEnabled(next, autoPrefs.StartWithoutWindow); err != nil {
			log.Printf("[autostart] update failed: %v", err)
			launchItem.SetChecked(isAutostartEnabled())
			return
		}
		autoEnabled = isAutostartEnabled()
		launchItem.SetChecked(autoEnabled)
	})
	hiddenItem.OnClick(func(*application.Context) {
		autoPrefs.StartWithoutWindow = hiddenItem.Checked()
		_ = saveAutostartPrefs(stateDir, autoPrefs)
		if isAutostartEnabled() {
			if err := setAutostartEnabled(true, autoPrefs.StartWithoutWindow); err != nil {
				log.Printf("[autostart] update hidden failed: %v", err)
			}
		}
	})
	menu.AddSeparator()
	menu.Add(trayCopy.Quit).OnClick(func(*application.Context) {
		app.Quit()
	})
	tray.SetMenu(menu)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
