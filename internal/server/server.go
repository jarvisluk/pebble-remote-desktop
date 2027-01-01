package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/compat"
	"github.com/jarvisluk/pebble-kit/desktop"
	v2 "github.com/jarvisluk/pebble-kit/desktop/v2"
	"github.com/jarvisluk/pebble-kit/diaglog"
	"github.com/jarvisluk/pebble-kit/mesh"
	"github.com/jarvisluk/pebble-kit/mesh/pathmgr"
	"github.com/jarvisluk/pebble-kit/mesh/upgrade"
	"github.com/jarvisluk/pebble-kit/pairing"
	"github.com/jarvisluk/pebble-kit/rendezvous"
	"github.com/jarvisluk/pebble-kit/terminal"
	"github.com/jarvisluk/pebble-kit/vault"
	"github.com/jarvisluk/pebble-remote-desktop/internal/bridge"
	"github.com/jarvisluk/pebble-remote-desktop/internal/update"
)

const (
	AppName               = "pebble-remote-desktop"
	DefaultVersion        = "0.1.0"
	DefaultMinPeerVersion = "1.0.0"

	localPermsCacheTTL              = 3 * time.Second
	displaysCacheTTL                = 3 * time.Second
	infoCacheTTL                    = 2 * time.Second
	bootstrapCacheTTL               = 1 * time.Second
	bootstrapCacheStaleTTL          = 30 * time.Second
	peersRespCacheTTL               = 1 * time.Second
	meshProfilesCacheTTL            = 2 * time.Second
	vaultCacheTTL                   = 1 * time.Second
	frameFreshTTL                   = 100 * time.Millisecond
	frameStaleTTL                   = 500 * time.Millisecond
	activeStreamFrameMaxAge         = 5 * time.Minute
	otherTargetActiveStreamFreshTTL = 10 * time.Second
	otherTargetActiveStreamStaleTTL = 30 * time.Second
	maxFrameCacheItems              = 64
	defaultSlowHTTPAPIThreshold     = 500 * time.Millisecond
	pebblePermErrLogInterval        = 30 * time.Second
)

type flightCall[V any] struct {
	done chan struct{}
	val  V
	err  error
}

type flightGroup[V any] struct {
	mu    sync.Mutex
	calls map[string]*flightCall[V]
}

func (g *flightGroup[V]) Do(key string, fn func() (V, error)) (V, error) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[string]*flightCall[V])
	}
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		<-c.done
		return c.val, c.err
	}
	c := &flightCall[V]{done: make(chan struct{})}
	g.calls[key] = c
	g.mu.Unlock()

	defer func() {
		g.mu.Lock()
		delete(g.calls, key)
		g.mu.Unlock()
		close(c.done)
	}()

	c.val, c.err = fn()
	return c.val, c.err
}

// funcPtr returns a stable non-zero identity pointer for a non-nil function
// variable without interface boxing or reflect.ValueOf overhead.
func funcPtr[F any](fn *F) uintptr {
	return *(*uintptr)(unsafe.Pointer(fn))
}

func (s *Server) permissionsFnPtr() uintptr {
	if s.permissionsFn == nil {
		return 0
	}
	return funcPtr(&s.permissionsFn)
}

func (s *Server) listPermissionsFnPtr() uintptr {
	if s.listPermissionsFn == nil {
		return 0
	}
	return funcPtr(&s.listPermissionsFn)
}

func (s *Server) displaysFnPtr() uintptr {
	if s.displaysFn == nil {
		return 0
	}
	return funcPtr(&s.displaysFn)
}

func (s *Server) frameFnPtr() uintptr {
	if s.frameFn == nil {
		return 0
	}
	return funcPtr(&s.frameFn)
}

func (s *Server) lanIPsFnPtr() uintptr {
	if s.meshPairing == nil || s.meshPairing.lanIPsFn == nil {
		return 0
	}
	return funcPtr(&s.meshPairing.lanIPsFn)
}

type cachedLocalPerms struct {
	resp      *desktop.PermissionsResponse
	summary   PermissionsSummary
	localJSON []byte
	expiresAt int64
	fnPtr     uintptr
}

type cachedDisplays struct {
	displays  []DisplayInfo
	jsonBytes []byte
	expiresAt int64
	fnPtr     uintptr
}

type cachedInfoPayload struct {
	jsonBytes      []byte
	expiresAt      int64
	permsFnPtr     uintptr
	listPermsFnPtr uintptr
	displaysFnPtr  uintptr
	meshID         string
}

type cachedBootstrapPayload struct {
	jsonBytes       []byte
	expiresAt       int64
	staleUntil      int64
	peersVersion    uint64
	settingsVersion uint64
	permsFnPtr      uintptr
	listPermsFnPtr  uintptr
	displaysFnPtr   uintptr
	lanIPsFnPtr     uintptr
	hostPort        string
	pebbleLinked    bool
	meshID          string
}

type cachedPeersRespPayload struct {
	jsonBytes    []byte
	expiresAt    int64
	peersVersion uint64
	lanIPsFnPtr  uintptr
	hostPort     string
	pebbleLinked bool
}

type cachedInvitesRespPayload struct {
	jsonBytes      []byte
	contentLength  []string
	expiresAt      int64
	invitesVersion uint64
	peersVersion   uint64
	lanIPsFnPtr    uintptr
	hostPort       string
	pebbleLinked   bool
}

type cachedPendingJoinsRespPayload struct {
	jsonBytes           []byte
	nextExpiryNano      int64
	pendingJoinsVersion uint64
}

type cachedVaultItems struct {
	items           []vault.ItemSummary
	jsonBytes       []byte
	contentLength   []string
	expiresAt       int64
	descriptorsOnce sync.Once
	descriptors     []autofill.CredentialDescriptor
}

type cachedVaultStatus struct {
	status    vault.VaultStatus
	jsonBytes []byte
	expiresAt int64
}

type cachedDiagnosticsPayload struct {
	jsonBytes       []byte
	uptimeSec       int64
	peersVersion    uint64
	invitesVersion  uint64
	inviteNextExp   int64
	vaultItemCount  int
	auditEventCount int
	pebbleLinked    bool
	pebbleReachable bool
	expiresAt       int64
}

type frameCacheKey struct {
	target     string
	windowID   string
	maxWidth   int
	quality    int
	hasHop     bool
	frameFnPtr uintptr
}

func (k frameCacheKey) flightKey() string {
	var buf [96]byte
	b := append(buf[:0], k.target...)
	b = append(b, '|')
	b = append(b, k.windowID...)
	b = append(b, '|')
	b = strconv.AppendInt(b, int64(k.maxWidth), 10)
	b = append(b, '|')
	b = strconv.AppendInt(b, int64(k.quality), 10)
	if k.hasHop {
		b = append(b, "|1"...)
	} else {
		b = append(b, "|0"...)
	}
	return string(b)
}

type cachedFrameEntry struct {
	key        frameCacheKey
	jpeg       []byte
	clHeader   []string
	storedAt   int64
	freshUntil int64
	staleUntil int64
	refreshing atomic.Bool
}

type activeStreamEntry struct {
	cancel context.CancelFunc
	target string
	mode   string
}

type CompatInfo struct {
	MinClientVersion string `json:"minClientVersion"`
}

type infoResponse struct {
	Hostname            string             `json:"hostname"`
	OS                  string             `json:"os"`
	Arch                string             `json:"arch"`
	NodeID              string             `json:"nodeId"`
	MeshID              string             `json:"meshId,omitempty"`
	MeshName            string             `json:"meshName,omitempty"`
	App                 string             `json:"app,omitempty"`
	Version             string             `json:"version,omitempty"`
	ProtocolVersion     int                `json:"protocolVersion,omitempty"`
	MinClientProtocol   int                `json:"minClientProtocol,omitempty"`
	Permissions         PermissionsSummary `json:"permissions"`
	Displays            []DisplayInfo      `json:"displays"`
	PebbleLinked        bool               `json:"pebbleLinked,omitempty"`
	LocalPebbleDetected bool               `json:"localPebbleDetected,omitempty"`
	OwnerAuthBridgeID   string             `json:"ownerAuthBridgeId,omitempty"`
	Compat              *CompatInfo        `json:"compat,omitempty"`
}

// PermissionsSummary reports OS privacy permissions needed for capture and input.
type PermissionsSummary struct {
	Platform        string `json:"platform,omitempty"`
	Required        bool   `json:"required"`
	ScreenRecording bool   `json:"screenRecording"`
	Accessibility   bool   `json:"accessibility"`
	Unknown         bool   `json:"unknown,omitempty"`
}

func appendPermissionsSummaryJSON(dst []byte, p PermissionsSummary) []byte {
	dst = append(dst, '{')
	if p.Platform != "" {
		dst = append(dst, `"platform":`...)
		dst = appendJSONString(dst, p.Platform)
		dst = append(dst, ',')
	}
	dst = append(dst, `"required":`...)
	dst = strconv.AppendBool(dst, p.Required)
	dst = append(dst, `,"screenRecording":`...)
	dst = strconv.AppendBool(dst, p.ScreenRecording)
	dst = append(dst, `,"accessibility":`...)
	dst = strconv.AppendBool(dst, p.Accessibility)
	if p.Unknown {
		dst = append(dst, `,"unknown":true`...)
	}
	dst = append(dst, '}')
	return dst
}

func appendInfoResponseJSON(dst []byte, resp *infoResponse) []byte {
	dst = append(dst, `{"hostname":`...)
	dst = appendJSONString(dst, resp.Hostname)
	dst = append(dst, `,"os":`...)
	dst = appendJSONString(dst, resp.OS)
	dst = append(dst, `,"arch":`...)
	dst = appendJSONString(dst, resp.Arch)
	dst = append(dst, `,"nodeId":`...)
	dst = appendJSONString(dst, resp.NodeID)
	if resp.MeshID != "" {
		dst = append(dst, `,"meshId":`...)
		dst = appendJSONString(dst, resp.MeshID)
	}
	if resp.MeshName != "" {
		dst = append(dst, `,"meshName":`...)
		dst = appendJSONString(dst, resp.MeshName)
	}
	if resp.App != "" {
		dst = append(dst, `,"app":`...)
		dst = appendJSONString(dst, resp.App)
	}
	if resp.Version != "" {
		dst = append(dst, `,"version":`...)
		dst = appendJSONString(dst, resp.Version)
	}
	if resp.ProtocolVersion > 0 {
		dst = append(dst, `,"protocolVersion":`...)
		dst = strconv.AppendInt(dst, int64(resp.ProtocolVersion), 10)
	}
	if resp.MinClientProtocol > 0 {
		dst = append(dst, `,"minClientProtocol":`...)
		dst = strconv.AppendInt(dst, int64(resp.MinClientProtocol), 10)
	}
	dst = append(dst, `,"permissions":`...)
	dst = appendPermissionsSummaryJSON(dst, resp.Permissions)
	dst = append(dst, `,"displays":`...)
	if resp.Displays == nil {
		dst = append(dst, "null"...)
	} else {
		dst = appendDisplaysArrayJSON(dst, resp.Displays)
	}
	if resp.PebbleLinked {
		dst = append(dst, `,"pebbleLinked":true`...)
	}
	if resp.LocalPebbleDetected {
		dst = append(dst, `,"localPebbleDetected":true`...)
	}
	if resp.OwnerAuthBridgeID != "" {
		dst = append(dst, `,"ownerAuthBridgeId":`...)
		dst = appendJSONString(dst, resp.OwnerAuthBridgeID)
	}
	if resp.Compat != nil && resp.Compat.MinClientVersion != "" {
		dst = append(dst, `,"compat":{"minClientVersion":`...)
		dst = appendJSONString(dst, resp.Compat.MinClientVersion)
		dst = append(dst, '}')
	}
	dst = append(dst, '}')
	return dst
}

func isDarwinPlatform(platform string) bool {
	return strings.EqualFold(strings.TrimSpace(platform), "darwin")
}

// DisplayInfo describes a physical or virtual display available for streaming.
type DisplayInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Primary bool   `json:"primary"`
}

// Config configures the pebble-remote-desktop HTTP/WebSocket server.
type Config struct {
	Version        string
	MinPeerVersion string
	NodeID         string
	Hostname       string
	DataDir        string
	ListenAddr     string
	Desktop        *desktop.Engine
	Vault          *vault.Service
	VaultStore     *bridge.FileVaultStore
	Autofill       *autofill.Engine
	Prober         autofill.ContextProber
	Audit          *bridge.RingAuditSink
	PebbleClient        *bridge.PebbleDaemonClient
	LocalPebbleDetected bool
	MeshIdentity        *mesh.Identity
	UI             fs.FS

	// Optional overrides for deterministic testing and host owner authentication.
	PermissionsFn     func(ctx context.Context) PermissionsSummary
	DisplaysFn        func(ctx context.Context) []DisplayInfo
	OwnerAuthFn       OwnerAuthFunc
	HostPIN           string
	Build             int
	UpdateManifestURL string
	UpdatePublicKey   string
	OnRestart         func(update.RestartRequest)
	OnPairingRequest  func()
	RendezvousURL     string
	RendezvousClient  *rendezvous.Client
}

// Server serves the pebble-remote-desktop REST API, desktop WebSocket stream, and embedded UI.
type Server struct {
	version                string
	minPeerVersion         string
	currentBuild           int
	updateManifestURL      string
	updatePublicKey        string
	onRestart              func(update.RestartRequest)
	onPairingRequest       func()
	updaterMu              sync.Mutex
	updater                *update.Manager
	nodeID                 string
	hostname               string
	dataDir                string
	listenAddr             string
	listenPortSource       string
	listenPort             string
	startedAt              time.Time
	localSessionToken      string
	localSessionTokenBytes []byte
	hostPIN                string
	ownerAuthFn            OwnerAuthFunc
	ownerAuthBridge        *ownerAuthBridge
	ownerAuthMu            sync.RWMutex
	ownerAuthTokens        map[string]time.Time
	peerSessions           *peerSessionTracker
	desktop                *desktop.Engine
	desktopSessionCoord    *desktop.SessionCoordinator
	desktopV2              *v2.Handler
	vault                  *vault.Service
	vaultStore             *bridge.FileVaultStore
	autofill               *autofill.Engine
	prober                 autofill.ContextProber
	audit                  *bridge.RingAuditSink
	pebbleClient           *bridge.PebbleDaemonClient
	localPebbleDetected    bool
	graceTokens            *pairing.GraceTokenRing
	terminals              *terminal.Manager
	uiFS                   fs.FS
	meshPairing            *meshPairingStore
	guestState             *guestHostState
	meshProfileMu          sync.RWMutex
	defaultMeshIDVal       string
	activeMeshID           string
	activeMeshName         string
	meshProfileStoreOnce   sync.Once
	meshProfileStore       *mesh.ProfileStore
	meshPunchNodeMu        sync.RWMutex
	meshPunchNodeFn        func() *mesh.Node
	lanAdvMu               sync.Mutex
	lanAdv                 *LANAdvertiser
	lanAdvMeshID           string
	lanAdvRefreshFn        func(meshID string)
	lanAdvStartFn          func(mesh.LANAdvertiserConfig) (*LANAdvertiser, error)
	lanAdvCloseFn          func() error
	lanAdvRestartFailures  atomic.Int64
	meshUpgradeOnce        sync.Once
	meshMigrator           *upgrade.Migrator
	peerCardStore          *upgrade.PeerCardStore
	meshUpgradeInitErr     error
	meshLocalCardCache     upgrade.LocalCardCache
	meshLocalPeerID        atomic.Pointer[string]
	meshIdentity           *mesh.Identity
	meshFallbacks          meshFallbackHandlers
	meshUpgradeStatusCache atomic.Pointer[cachedMeshUpgradeStatusPayload]
	peerCardsVersion       atomic.Uint64
	pathManagerOnce        sync.Once
	pathManager            *pathmgr.PathManager
	driverRegistryOnce     sync.Once
	driverRegistry         *mesh.DriverRegistry
	settings               *settingsStore
	events                 *eventBroker
	diagLogs               *diaglog.Store
	diagLogsOnce           sync.Once
	fallbackDiagLogs       *diaglog.Store
	diagLogsHTTPOnce       sync.Once
	diagLogsHTTP           *diaglog.HTTPHandler
	speedtestOnce          sync.Once
	speedtestHandler       *diaglog.SpeedtestHandler
	slowAPIThreshold       time.Duration
	sseHeartbeatInterval   time.Duration
	permissionsFn          func(ctx context.Context) PermissionsSummary
	listPermissionsFn      func(ctx context.Context) (*desktop.PermissionsResponse, error)
	requestPermissionFn    func(ctx context.Context, opts desktop.PermissionRequestOptions) (*desktop.PermissionRequestResult, error)
	displaysFn             func(ctx context.Context) []DisplayInfo
	frameFn                func(ctx context.Context, windowID string, maxWidth, quality int) (string, error)
	sendInputFn            func(ctx context.Context, ev desktop.UnifiedInput) error
	mux                    *http.ServeMux

	localPermsCache  atomic.Pointer[cachedLocalPerms]
	localPermsFlight flightGroup[*cachedLocalPerms]

	proxyPermsLast atomic.Pointer[cachedProxyPermsEntry]
	proxyPermsMu   sync.RWMutex
	proxyPermsMap  map[string]*cachedProxyPermsEntry

	displaysCache  atomic.Pointer[cachedDisplays]
	displaysFlight flightGroup[[]DisplayInfo]

	infoCache  atomic.Pointer[cachedInfoPayload]
	infoFlight flightGroup[[]byte]

	bootstrapCache      atomic.Pointer[cachedBootstrapPayload]
	bootstrapFlight     flightGroup[[]byte]
	bootstrapRefreshing atomic.Bool

	peersRespCache  atomic.Pointer[cachedPeersRespPayload]
	peersRespFlight flightGroup[[]byte]

	invitesRespCache      atomic.Pointer[cachedInvitesRespPayload]
	pendingJoinsRespCache atomic.Pointer[cachedPendingJoinsRespPayload]

	vaultItemsCache  atomic.Pointer[cachedVaultItems]
	vaultItemsFlight flightGroup[*cachedVaultItems]

	vaultStatusCache  atomic.Pointer[cachedVaultStatus]
	vaultStatusFlight flightGroup[*cachedVaultStatus]

	diagnosticsCache atomic.Pointer[cachedDiagnosticsPayload]

	healthJSON     []byte
	healthCLHeader []string

	activeStreamsMu        sync.Mutex
	activeStreams          map[uint64]activeStreamEntry
	activeStreamTargets    map[string]int
	activeVideoTargetsSnap atomic.Pointer[map[string]bool]
	activeStreamsCount     atomic.Int64
	activeVideoStreams     atomic.Int64
	nextStreamID           uint64

	frameCacheMu      sync.RWMutex
	frameCache        map[frameCacheKey]*cachedFrameEntry
	lastFrame         atomic.Pointer[cachedFrameEntry]
	frameFlight       flightGroup[[]byte]
	frameCacheMetrics frameCacheMetrics

	settingsSyncMetrics settingsSyncMetrics
	settingsSyncTimeout time.Duration

	localTokenPublished    atomic.Bool
	lastPebblePermErrLogNs atomic.Int64

	idleTrimMu             sync.Mutex
	idleTrimClosed         bool
	idleTrimTimer          *time.Timer
	postStreamTrimDelay    time.Duration
	idleSweepInterval      time.Duration
	idleOSMemoryTrimGap    time.Duration
	lastIdleOSMemoryTrimNs atomic.Int64
	freeOSMemoryFn         func()

	closeCtx    context.Context
	closeCancel context.CancelFunc
	bgMu        sync.RWMutex
	closed      bool
	bgWG        sync.WaitGroup
}

// New constructs a Server with all API routes and optional embedded static UI.
func New(cfg Config) *Server {
	version := strings.TrimSpace(cfg.Version)
	if version == "" {
		version = DefaultVersion
	}
	minPeerVersion := strings.TrimSpace(cfg.MinPeerVersion)
	if minPeerVersion == "" {
		minPeerVersion = DefaultMinPeerVersion
	}
	hostname := strings.TrimSpace(cfg.Hostname)
	if hostname == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			hostname = strings.TrimSpace(h)
		} else {
			hostname = "localhost"
		}
	}
	nodeID := strings.TrimSpace(cfg.NodeID)
	if nodeID == "" {
		nodeID = hostname
	}

	var diagPath string
	if dir := strings.TrimSpace(cfg.DataDir); dir != "" {
		diagPath = filepath.Join(dir, "debug-logs.jsonl")
	}

	closeCtx, closeCancel := context.WithCancel(context.Background())

	healthJSON, _ := json.Marshal(struct {
		OK      bool   `json:"ok"`
		App     string `json:"app"`
		Version string `json:"version"`
	}{
		OK:      true,
		App:     AppName,
		Version: version,
	})
	healthJSON = append(healthJSON, '\n')

	listenAddr := strings.TrimSpace(cfg.ListenAddr)
	listenPort := extractPortFast(listenAddr)
	localToken := generateLocalSessionToken()
	s := &Server{
		version:                version,
		minPeerVersion:         minPeerVersion,
		currentBuild:           cfg.Build,
		updateManifestURL:      strings.TrimSpace(cfg.UpdateManifestURL),
		updatePublicKey:        strings.TrimSpace(cfg.UpdatePublicKey),
		onRestart:              cfg.OnRestart,
		onPairingRequest:       cfg.OnPairingRequest,
		nodeID:                 nodeID,
		hostname:               hostname,
		dataDir:                strings.TrimSpace(cfg.DataDir),
		listenAddr:             listenAddr,
		listenPortSource:       listenAddr,
		listenPort:             listenPort,
		startedAt:              time.Now().UTC(),
		localSessionToken:      localToken,
		localSessionTokenBytes: []byte(localToken),
		hostPIN:                strings.TrimSpace(cfg.HostPIN),
		ownerAuthFn:            cfg.OwnerAuthFn,
		ownerAuthBridge:        loadOwnerAuthBridgeFromEnv(os.Getenv),
		peerSessions:           newPeerSessionTracker(),
		desktop:                cfg.Desktop,
		terminals:              terminal.NewManager(nil),
		vault:                  cfg.Vault,
		vaultStore:             cfg.VaultStore,
		autofill:               cfg.Autofill,
		prober:                 cfg.Prober,
		audit:                  cfg.Audit,
		pebbleClient:           cfg.PebbleClient,
		localPebbleDetected:    cfg.LocalPebbleDetected,
		graceTokens:            pairing.NewGraceTokenRing(pairing.GraceTokenRingConfig{}),
		meshIdentity:           cfg.MeshIdentity,
		uiFS:                   cfg.UI,
		meshPairing:            newMeshPairingStore(cfg.DataDir),
		guestState:             newGuestHostState(),
		defaultMeshIDVal:       computeDefaultMeshID(nodeID, hostname),
		settings:               newSettingsStore(cfg.DataDir),
		events:                 newEventBroker(),
		diagLogs:               diaglog.NewStore(diagPath, diaglog.DefaultCapacity),
		slowAPIThreshold:       defaultSlowHTTPAPIThreshold,
		sseHeartbeatInterval:   defaultSSEHeartbeatInterval,
		permissionsFn:          cfg.PermissionsFn,
		displaysFn:             cfg.DisplaysFn,
		mux:                    http.NewServeMux(),
		healthJSON:             healthJSON,
		healthCLHeader:         contentLengthHeader(len(healthJSON)),
		closeCtx:               closeCtx,
		closeCancel:            closeCancel,
	}
	if s.pebbleClient != nil {
		s.pebbleClient.SetOnMeshIDChange(func(string) {
			s.refreshLANAdvertiser()
		})
	}
	if strings.TrimSpace(s.dataDir) != "" {
		_, _, _ = s.ensureMeshUpgradeReady()
		if active, err := s.profileStore().LoadActiveProfile(); err == nil && active != nil && strings.TrimSpace(active.MeshID) != "" {
			s.meshProfileMu.Lock()
			s.activeMeshID = strings.TrimSpace(active.MeshID)
			s.activeMeshName = strings.TrimSpace(active.MeshName)
			s.meshProfileMu.Unlock()
		}
	}
	if cfg.RendezvousClient != nil {
		s.guestState.setRendezvousClient(cfg.RendezvousClient)
	} else {
		rvURL := strings.TrimSpace(cfg.RendezvousURL)
		if rvURL == "" {
			rvURL = strings.TrimSpace(os.Getenv("PEBBLE_RENDEZVOUS_URL"))
		}
		if rvURL != "" {
			if rvClient, err := rendezvous.NewClient(rvURL); err == nil {
				s.guestState.setRendezvousClient(rvClient)
			}
		}
	}
	desktopSessionCoord := desktop.NewSessionCoordinator(nil, nil)
	s.desktopSessionCoord = desktopSessionCoord
	v2Opts := v2.Options{
		Engine:             s.desktop,
		SessionCoordinator: desktopSessionCoord,
		Target:             s.nodeID,
		CanonicalTarget:    s.nodeID,
		CheckOrigin:        isSameOriginRequest,
		SendInput: func(ctx context.Context, ev desktop.UnifiedInput) error {
			if p, ok := authPrincipalFromContext(ctx); ok && !p.IsHost && !s.settings.Get().AllowPeerControl {
				return errors.New("peer control is disabled by host policy")
			}
			return s.dispatchInput(ctx, ev)
		},
		Permissions: func(ctx context.Context) v2.PermissionsState {
			p := s.getPermissions(ctx)
			if !p.Required {
				return v2.PermissionsState{
					ScreenRecording: "not_required",
					Accessibility:   "not_required",
				}
			}
			status := func(granted bool) string {
				if granted {
					return "granted"
				}
				return "denied"
			}
			return v2.PermissionsState{
				ScreenRecording: status(p.ScreenRecording),
				Accessibility:   status(p.Accessibility),
			}
		},
	}
	if cfg.DisplaysFn != nil {
		v2Opts.DisplayMetrics = func(ctx context.Context) desktop.DisplayMetrics {
			displays := s.getDisplays(ctx)
			if len(displays) == 0 {
				return desktop.DisplayMetrics{}
			}
			chosen := displays[0]
			for _, d := range displays {
				if d.Primary {
					chosen = d
					break
				}
			}
			return desktop.DisplayMetrics{
				LogicalWidth:  float64(chosen.Width),
				LogicalHeight: float64(chosen.Height),
				PixelWidth:    chosen.Width,
				PixelHeight:   chosen.Height,
			}
		}
	}
	v2Opts.OnTelemetry = s.logDesktopDiag
	s.desktopV2 = v2.NewHandler(v2Opts)
	s.registerRoutes()
	s.startIdleMemorySweeper()
	return s
}

// PublishLocalSessionToken writes this Server's per-process loopback session
// token to <dataDir>/local-session.token. Callers should invoke this only after
// successfully binding the primary listening socket so a failing or secondary
// process never overwrites an active daemon's token file.
func (s *Server) PublishLocalSessionToken() error {
	if s == nil {
		return nil
	}
	if strings.TrimSpace(s.dataDir) == "" {
		return nil
	}
	if err := writeLocalSessionTokenFile(s.dataDir, s.localSessionToken); err != nil {
		return err
	}
	s.localTokenPublished.Store(true)
	return nil
}

// StartDaemonEventSync subscribes the linked Pebble host-daemon client to
// bot-hub's /api/events SSE stream, immediately invalidating local HTTP caches
// and bridging peer/vault/status/pairing updates into PRD's ssebroker.
func (s *Server) StartDaemonEventSync() {
	if s == nil || s.pebbleClient == nil {
		return
	}
	s.pebbleClient.StartEventSync(s.closeCtx, s.handleDaemonSSEEvent)
	s.PrewarmBootstrap()
}

// LocalSessionToken returns the per-process 256-bit loopback host session token.
func (s *Server) LocalSessionToken() string {
	return s.localSessionToken
}

func (s *Server) trackBG() bool {
	s.bgMu.RLock()
	if s.closed {
		s.bgMu.RUnlock()
		return false
	}
	s.bgWG.Add(1)
	s.bgMu.RUnlock()
	return true
}

func (s *Server) notifyPairingRequest() {
	if s == nil || s.onPairingRequest == nil {
		return
	}
	if !s.trackBG() {
		return
	}
	fn := s.onPairingRequest
	go func() {
		defer s.bgWG.Done()
		fn()
	}()
}

// Close cancels active hijacked streams and background refresh tasks, then waits
// for their cleanup (including diagnostic log flushes) to complete.
func (s *Server) Close() {
	if s == nil {
		return
	}
	if s.diagLogs != nil {
		_ = s.diagLogs.Close()
	}
	s.bgMu.Lock()
	s.closed = true
	s.bgMu.Unlock()
	s.closeIdleMemoryTrim()
	if s.closeCancel != nil {
		s.closeCancel()
	}
	if s.pebbleClient != nil {
		s.pebbleClient.StopEventSync()
	}
	if s.events != nil {
		s.events.close()
	}
	if s.terminals != nil {
		s.terminals.Close()
	}
	s.updaterMu.Lock()
	u := s.updater
	s.updaterMu.Unlock()
	if u != nil {
		u.Close()
	}
	s.disconnectActiveStreams()
	s.closeMeshFallbacks()
	s.lanAdvMu.Lock()
	lanAdv := s.lanAdv
	lanAdvCloseFn := s.lanAdvCloseFn
	s.lanAdv = nil
	s.lanAdvMu.Unlock()
	if lanAdvCloseFn != nil {
		_ = lanAdvCloseFn()
	} else if lanAdv != nil {
		_ = lanAdv.Close()
	}
	s.bgWG.Wait()
	if s.meshPairing != nil {
		s.meshPairing.Close()
	}
	if s.localTokenPublished.Swap(false) {
		removeLocalSessionTokenFile(s.dataDir, s.localSessionToken)
	}
}

// Handler returns the root http.Handler wrapped with strict same-origin CORS, session token auth, and slow API telemetry.
func (s *Server) Handler() http.Handler {
	return lanCORSMiddleware(s.authMiddleware(s.slowAPIMiddleware(s.mux)))
}

func (s *Server) registerRoutes() {
	// Health, Host Info, Bootstrap, Diagnostics, Realtime Events & Settings
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writePreEncodedJSONWithLength(w, http.StatusOK, healthzOKJSON, healthzOKCLHeader)
	})
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/info", s.handleInfo)
	s.mux.HandleFunc("GET /api/bootstrap", s.handleBootstrap)
	s.mux.HandleFunc("GET /api/diagnostics", s.handleDiagnostics)
	s.mux.HandleFunc("GET /api/debug/logs", s.handleDebugLogsGet)
	s.mux.HandleFunc("POST /api/debug/logs", s.handleDebugLogsPost)
	s.mux.HandleFunc("DELETE /api/debug/logs", s.handleDebugLogsClear)
	s.mux.HandleFunc("GET /api/debug/speedtest", s.handleSpeedtestGet)
	s.mux.HandleFunc("POST /api/debug/speedtest", s.handleSpeedtestPost)
	s.mux.HandleFunc("GET /api/events", s.handleEventsSSE)
	s.mux.HandleFunc("GET /api/settings", s.handleSettingsGet)
	s.mux.HandleFunc("PATCH /api/settings", s.handleSettingsPatch)
	s.mux.HandleFunc("GET /api/sync/settings", s.handleSyncSettingsGet)
	s.mux.HandleFunc("POST /api/sync/settings", s.handleSyncSettingsPost)

	// Self-Update Management
	s.mux.HandleFunc("GET /api/update/status", s.handleUpdateStatus)
	s.mux.HandleFunc("POST /api/update/check", s.handleUpdateCheck)
	s.mux.HandleFunc("POST /api/update/apply", s.handleUpdateApply)
	s.mux.HandleFunc("POST /api/update/cancel", s.handleUpdateCancel)
	s.mux.HandleFunc("PATCH /api/update/config", s.handleUpdateConfig)
	s.mux.HandleFunc("PUT /api/update/config", s.handleUpdateConfig)
	s.mux.HandleFunc("GET /api/update/self-bundle", s.handleUpdateSelfBundle)
	s.mux.HandleFunc("GET /api/update/release-artifact", s.handleUpdateReleaseArtifact)
	s.mux.HandleFunc("POST /api/update/peer-offer", s.handleUpdatePeerOffer)

	// Desktop Capture & V2 Hardware Streaming (Video, Control, Audio, File Transfer)
	s.mux.HandleFunc("GET /api/desktop/displays", s.handleDesktopDisplays)
	s.mux.HandleFunc("GET /api/desktop/frame", s.handleDesktopFrame)
	s.mux.HandleFunc("GET /api/desktop/permissions", s.handleDesktopPermissions)
	s.mux.HandleFunc("POST /api/desktop/permissions/request", s.handleDesktopPermissionRequest)
	s.mux.HandleFunc("POST /api/desktop/input", s.handleDesktopInput)
	s.mux.HandleFunc("GET /ws/desktop/v2", s.handleDesktopVideoWS)
	s.mux.HandleFunc("GET /api/desktop/v2/video", s.handleDesktopVideoWS)
	s.mux.HandleFunc("GET /api/desktop/v2/video/ws", s.handleDesktopVideoWS)
	s.mux.HandleFunc("GET /ws/desktop/control", s.handleDesktopControlWS)
	s.mux.HandleFunc("GET /api/desktop/v2/control", s.handleDesktopControlWS)
	s.mux.HandleFunc("GET /api/desktop/v2/control/ws", s.handleDesktopControlWS)
	s.mux.HandleFunc("GET /ws/desktop/audio", s.handleDesktopAudioWS)
	s.mux.HandleFunc("GET /api/desktop/v2/audio", s.handleDesktopAudioWS)
	s.mux.HandleFunc("GET /api/desktop/v2/audio/ws", s.handleDesktopAudioWS)
	s.mux.HandleFunc("/api/desktop/v2/files", s.handleDesktopV2Files)
	s.mux.HandleFunc("/api/desktop/v2/files/{name}", s.handleDesktopV2FilesPath)

	// Direct Interactive Terminal (Zero Video Stream Overhead)
	s.mux.HandleFunc("GET /api/terminal/targets", s.handleTerminalTargets)
	s.mux.HandleFunc("GET /api/terminals", s.handleTerminalsList)
	s.mux.HandleFunc("POST /api/terminals", s.handleTerminalsCreate)
	s.mux.HandleFunc("DELETE /api/terminals/{termId}", s.handleTerminalsDelete)
	s.mux.HandleFunc("GET /api/terminals/{termId}/ws", s.handleTerminalWS)
	s.mux.HandleFunc("GET /ws/terminals/{termId}", s.handleTerminalWS)

	// Vault CRUD, Reveal, Checkout, Status, Export/Import & TOTP
	s.mux.HandleFunc("GET /api/vault/items", s.handleVaultListItems)
	s.mux.HandleFunc("POST /api/vault/items", s.handleVaultCreateItem)
	s.mux.HandleFunc("PUT /api/vault/items/{id}", s.handleVaultUpdateItem)
	s.mux.HandleFunc("PATCH /api/vault/items/{id}", s.handleVaultUpdateItem)
	s.mux.HandleFunc("DELETE /api/vault/items/{id}", s.handleVaultDeleteItem)
	s.mux.HandleFunc("GET /api/vault/items/{id}/totp", s.handleVaultItemTOTP)
	s.mux.HandleFunc("POST /api/vault/items/{id}/reveal", s.handleVaultRevealItem)
	s.mux.HandleFunc("POST /api/vault/otp", s.handleVaultOTP)
	s.mux.HandleFunc("POST /api/vault/passkey/assert", s.handleVaultPasskeyAssert)
	s.mux.HandleFunc("POST /api/vault/checkout", s.handleVaultCheckout)
	s.mux.HandleFunc("GET /api/vault/status", s.handleVaultStatus)
	s.mux.HandleFunc("POST /api/vault/export", s.handleVaultExport)
	s.mux.HandleFunc("POST /api/vault/import", s.handleVaultImport)

	// Zero-Clipboard Autofill
	s.mux.HandleFunc("POST /api/autofill/probe", s.handleAutofillProbe)
	s.mux.HandleFunc("POST /api/autofill/match", s.handleAutofillMatch)
	s.mux.HandleFunc("POST /api/autofill/challenge", s.handleAutofillChallenge)
	s.mux.HandleFunc("POST /api/autofill/execute", s.handleAutofillExecute)
	s.mux.HandleFunc("GET /api/autofill/audit", s.handleAutofillAudit)

	// Mesh QR Pairing & Onboarding
	s.mux.HandleFunc("POST /api/mesh/invites", s.handleMeshInvitesCreate)
	s.mux.HandleFunc("GET /api/mesh/invites", s.handleMeshInvitesList)
	s.mux.HandleFunc("DELETE /api/mesh/invites/{id}", s.handleMeshInviteDelete)
	s.mux.HandleFunc("POST /api/mesh/join", s.handleMeshJoin)
	s.mux.HandleFunc("POST /api/mesh/lan-join", s.handleMeshLANJoin)
	s.mux.HandleFunc("GET /api/mesh/join-requests", s.handleMeshJoinRequestsList)
	s.mux.HandleFunc("GET /api/mesh/join-requests/{id}", s.handleMeshJoinRequestPoll)
	s.mux.HandleFunc("POST /api/mesh/join-requests/{id}/approve", s.handleMeshJoinRequestApprove)
	s.mux.HandleFunc("POST /api/mesh/join-requests/{id}/reject", s.handleMeshJoinRequestReject)
	s.mux.HandleFunc("POST /api/mesh/leave", s.handleMeshLeave)
	s.mux.HandleFunc("GET /api/mesh/profiles", s.handleMeshProfilesList)
	s.mux.HandleFunc("POST /api/mesh/profiles/{meshId}/switch", s.handleMeshProfileSwitch)
	s.mux.HandleFunc("GET /api/mesh/peers", s.handleMeshPeersList)
	s.mux.HandleFunc("GET /api/peers", s.handleMeshPeersList)
	s.mux.HandleFunc("GET /api/hosts", s.handleMeshPeersList)
	s.mux.HandleFunc("DELETE /api/mesh/peers/{id}", s.handleMeshPeerDelete)
	s.mux.HandleFunc("GET /api/mesh/upgrade-status", s.handleMeshUpgradeStatus)
	s.mux.HandleFunc("POST /api/mesh/peer-card", s.handleMeshPeerCard)
	s.mux.HandleFunc("GET /api/mesh/transport-status", s.handleMeshTransportStatus)
	s.mux.HandleFunc("POST /api/mesh/punch", s.handleMeshPunch)
	s.registerMeshFallbackRoutes()

	// Temporary Host/Guest Remote Assist API
	s.mux.HandleFunc("POST /api/guest/session", s.handleGuestSessionCreate)
	s.mux.HandleFunc("GET /api/guest/session", s.handleGuestSessionGet)
	s.mux.HandleFunc("DELETE /api/guest/session", s.handleGuestSessionKill)
	s.mux.HandleFunc("POST /api/guest/session/join", s.handleGuestSessionJoin)
	s.mux.HandleFunc("POST /api/guest/session/approve", s.handleGuestSessionApprove)
	s.mux.HandleFunc("POST /api/guest/session/reject", s.handleGuestSessionReject)
	s.mux.HandleFunc("POST /api/guest/session/pause", s.handleGuestSessionPause)
	s.mux.HandleFunc("POST /api/guest/session/blackout", s.handleGuestSessionBlackout)
	s.mux.HandleFunc("POST /api/guest/session/kill", s.handleGuestSessionKill)

	// Embedded Web UI
	if s.uiFS != nil {
		if sub, err := fs.Sub(s.uiFS, "static"); err == nil {
			s.mux.Handle("/", newStaticAssetHandler(sub))
		} else {
			s.mux.Handle("/", newStaticAssetHandler(s.uiFS))
		}
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writePreEncodedJSONWithLength(w, http.StatusOK, s.healthJSON, s.healthCLHeader)
}

func (s *Server) invalidatePermissionsCache() {
	s.localPermsCache.Store(nil)
	s.proxyPermsLast.Store(nil)
	s.proxyPermsMu.Lock()
	clear(s.proxyPermsMap)
	s.proxyPermsMu.Unlock()
	s.infoCache.Store(nil)
	s.bootstrapCache.Store(nil)
	if s.pebbleClient != nil {
		s.pebbleClient.InvalidateDesktopPermissionsCache("")
	}
}

func (s *Server) registerActiveStream(cancel context.CancelFunc) uint64 {
	return s.registerActiveStreamForTarget("", "", cancel)
}

func (s *Server) rebuildActiveVideoTargetsLocked() {
	if len(s.activeStreamTargets) == 0 {
		s.activeVideoTargetsSnap.Store(nil)
		return
	}
	snap := make(map[string]bool, len(s.activeStreamTargets))
	for target, count := range s.activeStreamTargets {
		if count > 0 {
			snap[target] = true
		}
	}
	if len(snap) == 0 {
		s.activeVideoTargetsSnap.Store(nil)
		return
	}
	s.activeVideoTargetsSnap.Store(&snap)
}

func (s *Server) registerActiveStreamForTarget(target, mode string, cancel context.CancelFunc) uint64 {
	normTarget := trimASCIIWhitespace(target)
	s.activeStreamsMu.Lock()
	if s.activeStreams == nil {
		s.activeStreams = make(map[uint64]activeStreamEntry)
	}
	s.nextStreamID++
	id := s.nextStreamID
	s.activeStreams[id] = activeStreamEntry{
		cancel: cancel,
		target: normTarget,
		mode:   mode,
	}
	if mode == "video" {
		if s.activeStreamTargets == nil {
			s.activeStreamTargets = make(map[string]int, 4)
		}
		if normTarget != "" {
			prev := s.activeStreamTargets[normTarget]
			s.activeStreamTargets[normTarget] = prev + 1
			if prev == 0 {
				s.rebuildActiveVideoTargetsLocked()
			}
		}
		s.activeVideoStreams.Add(1)
	}
	s.activeStreamsCount.Store(int64(len(s.activeStreams)))
	s.activeStreamsMu.Unlock()
	s.cancelIdleMemoryTrim()
	return id
}

func (s *Server) unregisterActiveStream(id uint64) {
	becameIdle := false
	s.activeStreamsMu.Lock()
	if entry, ok := s.activeStreams[id]; ok {
		delete(s.activeStreams, id)
		if entry.mode == "video" {
			if entry.target != "" && s.activeStreamTargets != nil {
				if n := s.activeStreamTargets[entry.target] - 1; n <= 0 {
					delete(s.activeStreamTargets, entry.target)
					s.rebuildActiveVideoTargetsLocked()
				} else {
					s.activeStreamTargets[entry.target] = n
				}
			}
			s.activeVideoStreams.Add(-1)
		}
		remaining := int64(len(s.activeStreams))
		s.activeStreamsCount.Store(remaining)
		becameIdle = remaining == 0
	}
	s.activeStreamsMu.Unlock()
	if becameIdle {
		s.schedulePostStreamIdleTrim()
	}
}

func (s *Server) hasActiveVideoStreamForTarget(target string) bool {
	if s.activeVideoStreams.Load() <= 0 {
		return false
	}
	snapPtr := s.activeVideoTargetsSnap.Load()
	if snapPtr == nil {
		return false
	}
	normTarget := trimASCIIWhitespace(target)
	if normTarget == "" {
		normTarget = "local"
	}
	return (*snapPtr)[normTarget]
}

func (s *Server) hasAnyActiveVideoStream() bool {
	return s.activeVideoStreams.Load() > 0
}

// activeVideoStreamState returns whether normTarget (already trimmed) has an
// active video stream and whether any video stream is active overall, using a
// single atomic load of activeVideoStreams and activeVideoTargetsSnap.
func (s *Server) activeVideoStreamState(normTarget string) (activeForTarget, anyActive bool) {
	if s.activeVideoStreams.Load() <= 0 {
		return false, false
	}
	snapPtr := s.activeVideoTargetsSnap.Load()
	if snapPtr == nil {
		return false, true
	}
	if normTarget == "" {
		normTarget = "local"
	}
	return (*snapPtr)[normTarget], true
}

// snapshotActiveVideoTargets returns an immutable point-in-time snapshot of
// active video stream targets. Callers must not mutate the returned map.
func (s *Server) snapshotActiveVideoTargets() map[string]bool {
	if s.activeVideoStreams.Load() <= 0 {
		return nil
	}
	snapPtr := s.activeVideoTargetsSnap.Load()
	if snapPtr == nil || len(*snapPtr) == 0 {
		return nil
	}
	return *snapPtr
}

func (s *Server) disconnectActiveStreams() int {
	if s.activeStreamsCount.Load() == 0 {
		return 0
	}
	s.activeStreamsMu.Lock()
	if len(s.activeStreams) == 0 {
		s.activeStreamsCount.Store(0)
		s.activeVideoStreams.Store(0)
		clear(s.activeStreamTargets)
		s.activeVideoTargetsSnap.Store(nil)
		s.activeStreamsMu.Unlock()
		return 0
	}
	old := s.activeStreams
	s.activeStreams = nil
	clear(s.activeStreamTargets)
	s.activeVideoTargetsSnap.Store(nil)
	s.activeStreamsCount.Store(0)
	s.activeVideoStreams.Store(0)
	s.activeStreamsMu.Unlock()

	for _, entry := range old {
		if entry.cancel != nil {
			entry.cancel()
		}
	}
	return len(old)
}

func (s *Server) clearFrameCache() {
	s.lastFrame.Store(nil)
	s.frameCacheMu.RLock()
	empty := len(s.frameCache) == 0
	s.frameCacheMu.RUnlock()
	if empty {
		return
	}
	s.frameCacheMu.Lock()
	clear(s.frameCache)
	s.frameCacheMu.Unlock()
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	permsPtr := s.permissionsFnPtr()
	listPermsPtr := s.listPermissionsFnPtr()
	displaysPtr := s.displaysFnPtr()
	curMeshID := s.currentMeshID()

	now := time.Now().UnixNano()
	if snap := s.infoCache.Load(); snap != nil &&
		now < snap.expiresAt &&
		snap.permsFnPtr == permsPtr &&
		snap.listPermsFnPtr == listPermsPtr &&
		snap.displaysFnPtr == displaysPtr &&
		snap.meshID == curMeshID {
		writePreEncodedJSON(w, http.StatusOK, snap.jsonBytes)
		return
	}

	raw, err := s.buildInfoPayload(r.Context(), permsPtr, listPermsPtr, displaysPtr, curMeshID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writePreEncodedJSON(w, http.StatusOK, raw)
}

func (s *Server) buildInfoPayload(baseCtx context.Context, permsPtr, listPermsPtr, displaysPtr uintptr, curMeshID string) ([]byte, error) {
	return s.infoFlight.Do("info|"+curMeshID, func() ([]byte, error) {
		if snap := s.infoCache.Load(); snap != nil &&
			time.Now().UnixNano() < snap.expiresAt &&
			snap.permsFnPtr == permsPtr &&
			snap.listPermsFnPtr == listPermsPtr &&
			snap.displaysFnPtr == displaysPtr &&
			snap.meshID == curMeshID {
			return snap.jsonBytes, nil
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), 3*time.Second)
		defer cancel()

		var (
			perms    PermissionsSummary
			displays []DisplayInfo
			wg       sync.WaitGroup
		)
		wg.Add(2)
		go func() {
			defer wg.Done()
			perms = s.getPermissions(ctx)
		}()
		go func() {
			defer wg.Done()
			displays = s.getDisplays(ctx)
		}()
		wg.Wait()

		ownerAuthBridgeID := ""
		if s.ownerAuthBridge != nil {
			ownerAuthBridgeID = s.ownerAuthBridge.bridgeID
		}
		resp := infoResponse{
			Hostname:            s.hostname,
			OS:                  runtime.GOOS,
			Arch:                runtime.GOARCH,
			NodeID:              s.nodeID,
			MeshID:              curMeshID,
			MeshName:            s.currentMeshName(),
			App:                 compat.AppPebbleDesktop,
			Version:             s.version,
			ProtocolVersion:     compat.CurrentProtocol,
			MinClientProtocol:   1,
			Permissions:         perms,
			Displays:            displays,
			PebbleLinked:        s.pebbleClient != nil,
			LocalPebbleDetected: s.localPebbleDetected && s.pebbleClient == nil,
			OwnerAuthBridgeID:   ownerAuthBridgeID,
			Compat:              &CompatInfo{MinClientVersion: DefaultMinClientVersion},
		}
		encoded := appendInfoResponseJSON(make([]byte, 0, 256+len(displays)*96), &resp)
		encoded = append(encoded, '\n')
		s.infoCache.Store(&cachedInfoPayload{
			jsonBytes:      encoded,
			expiresAt:      time.Now().Add(infoCacheTTL).UnixNano(),
			permsFnPtr:     permsPtr,
			listPermsFnPtr: listPermsPtr,
			displaysFnPtr:  displaysPtr,
			meshID:         curMeshID,
		})
		return encoded, nil
	})
}

func (s *Server) getPermissions(ctx context.Context) PermissionsSummary {
	if s.permissionsFn != nil {
		out := s.permissionsFn(ctx)
		if strings.TrimSpace(out.Platform) == "" {
			out.Platform = runtime.GOOS
			out.Required = isDarwinPlatform(out.Platform)
		}
		return out
	}
	var out PermissionsSummary
	if snap, err := s.inspectLocalPermissionsCached(ctx); err == nil && snap != nil {
		out = snap.summary
	} else {
		out = permissionsSummaryFromResponse(nil)
		if out.Required {
			// Local permission inspection failed or returned nil; degrade to unknown
			// rather than falsely reporting TCC permissions as denied.
			out.Unknown = true
		}
	}
	// When linked to a local Pebble host-daemon on macOS, frames can be proxied through it
	// even if this standalone CLI binary lacks macOS TCC grants. If the fallback probe fails,
	// degrade to unknown instead of asserting denied.
	if s.pebbleClient != nil && out.Required && (!out.ScreenRecording || !out.Accessibility) {
		if daemonResp, pErr := s.pebbleClient.FetchDesktopPermissions(ctx, "local"); pErr == nil && daemonResp != nil {
			daemonPerms := permissionsSummaryFromResponse(daemonResp)
			out.ScreenRecording = out.ScreenRecording || daemonPerms.ScreenRecording
			out.Accessibility = out.Accessibility || daemonPerms.Accessibility
			if out.ScreenRecording && out.Accessibility {
				out.Unknown = false
			}
		} else {
			out.Unknown = true
			if pErr != nil {
				s.logPebblePermissionsFetchErr("info_permissions", pErr)
			}
		}
	}
	return out
}

func (s *Server) logPebblePermissionsFetchErr(caller string, err error) {
	if s == nil || err == nil {
		return
	}
	nowNs := time.Now().UnixNano()
	prevNs := s.lastPebblePermErrLogNs.Load()
	if prevNs > 0 && nowNs-prevNs < int64(pebblePermErrLogInterval) {
		return
	}
	if !s.lastPebblePermErrLogNs.CompareAndSwap(prevNs, nowNs) {
		return
	}
	level := "debug"
	reason := "error"
	msg := fmt.Sprintf("pebble_local_permissions_fallback_failed caller=%s", caller)
	switch {
	case errors.Is(err, bridge.ErrPebbleDaemonUnauthorized):
		level = "warn"
		reason = "unauthorized"
		msg = fmt.Sprintf("pebble_local_permissions_fallback_unauthorized caller=%s", caller)
	case errors.Is(err, bridge.ErrPebbleDaemonUnreachable):
		reason = "unreachable"
	}
	s.logDiag(level, "desktop", msg, map[string]string{
		"caller": caller,
		"reason": reason,
		"error":  err.Error(),
	})
}

func normalizePlatformFast(raw string) string {
	p := trimASCIIWhitespace(raw)
	if p == "" {
		return runtime.GOOS
	}
	switch {
	case strings.EqualFold(p, "darwin"):
		return "darwin"
	case strings.EqualFold(p, "linux"):
		return "linux"
	case strings.EqualFold(p, "windows"):
		return "windows"
	default:
		return strings.ToLower(p)
	}
}

func isPermissionStatusGranted(raw string) bool {
	s := trimASCIIWhitespace(raw)
	return strings.EqualFold(s, "granted") || strings.EqualFold(s, "not_required")
}

func permissionsSummaryFromResponse(resp *desktop.PermissionsResponse) PermissionsSummary {
	platform := runtime.GOOS
	if resp != nil {
		platform = normalizePlatformFast(resp.Platform)
	}
	required := isDarwinPlatform(platform)
	if !required {
		return PermissionsSummary{
			Platform:        platform,
			Required:        false,
			ScreenRecording: true,
			Accessibility:   true,
		}
	}
	out := PermissionsSummary{
		Platform: platform,
		Required: true,
	}
	if resp == nil {
		return out
	}
	for _, it := range resp.Items {
		granted := isPermissionStatusGranted(it.Status)
		switch it.ID {
		case "screen_recording":
			out.ScreenRecording = granted
		case "accessibility":
			out.Accessibility = granted
		}
	}
	return out
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if fl, ok := r.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := r.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, fmt.Errorf("response writer does not support hijacking")
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func asciiContainsFold(s, substr string) bool {
	n := len(substr)
	if n == 0 {
		return true
	}
	if len(s) < n {
		return false
	}
	for i := 0; i <= len(s)-n; i++ {
		match := true
		for j := 0; j < n; j++ {
			a := s[i+j]
			b := substr[j]
			if a == b {
				continue
			}
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func isStreamingAPIPath(r *http.Request) bool {
	if r == nil {
		return true
	}
	p := r.URL.Path
	if !strings.HasPrefix(p, "/api/") {
		return true
	}
	if upg := headerFirstFast(r.Header, "Upgrade"); upg != "" && strings.EqualFold(upg, "websocket") {
		return true
	}
	if accept := headerFirstFast(r.Header, "Accept"); accept != "" && asciiContainsFold(accept, "text/event-stream") {
		return true
	}
	// Single-pass segment scan over p[4:] (starts with '/'), avoiding 6 repeated full-string scans.
	rest := p[4:]
	for i := 0; i < len(rest); i++ {
		if rest[i] != '/' {
			continue
		}
		tail := rest[i+1:]
		if len(tail) < 2 {
			continue
		}
		switch tail[0] {
		case 'e':
			if strings.HasPrefix(tail, "events") {
				return true
			}
		case 's':
			if strings.HasPrefix(tail, "stream") {
				return true
			}
		case 'v':
			if strings.HasPrefix(tail, "video") {
				return true
			}
		case 'a':
			if strings.HasPrefix(tail, "audio") {
				return true
			}
		case 'w':
			if strings.HasPrefix(tail, "ws") {
				return true
			}
		case 'd':
			if strings.HasPrefix(tail, "desktop/v2/control") {
				return true
			}
		}
	}
	return false
}

var statusRecorderPool = sync.Pool{
	New: func() any {
		return &statusRecorder{}
	},
}

func (s *Server) slowAPIMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isStreamingAPIPath(r) {
			next.ServeHTTP(w, r)
			return
		}
		threshold := s.slowAPIThreshold
		if threshold <= 0 {
			threshold = defaultSlowHTTPAPIThreshold
		}
		start := time.Now()
		rec := statusRecorderPool.Get().(*statusRecorder)
		rec.ResponseWriter = w
		rec.status = http.StatusOK
		next.ServeHTTP(rec, r)
		status := rec.status
		rec.ResponseWriter = nil
		statusRecorderPool.Put(rec)
		if dur := time.Since(start); dur >= threshold {
			s.logDiag("warn", "perf", fmt.Sprintf("slow_http_api %s %s (%dms)", r.Method, r.URL.Path, dur.Milliseconds()), map[string]string{
				"method": r.Method,
				"path":   r.URL.Path,
				"status": strconv.Itoa(status),
				"durMs":  strconv.FormatInt(dur.Milliseconds(), 10),
			})
		}
	})
}

type cachedOriginHeader struct {
	origin string
	slice  []string
}

var (
	corsAllowCredentialsHeader = []string{"true"}
	corsVaryOriginHeader       = []string{"Origin"}
	corsAllowMethodsHeader     = []string{"GET, POST, PUT, PATCH, DELETE, OPTIONS"}
	corsAllowHeadersHeader     = []string{"Content-Type, Authorization, X-Pebble-Join-Nonce, X-Pebble-Local-Token, X-Pebble-Host-PIN, X-Pebble-Owner-Auth-Token, X-Pebble-Client, X-Pebble-Client-Id, X-Pebble-Protocol, X-Pebble-Version, X-Pebble-App, X-Pebble-Trace-ID, X-Pebble-Client-Transport"}
	corsExposeHeadersHeader    = []string{"X-Pebble-Owner-Auth-Token, X-Pebble-Protocol, X-Pebble-Version, X-Pebble-App"}
)

func lanCORSMiddleware(next http.Handler) http.Handler {
	var originCache atomic.Pointer[cachedOriginHeader]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := trimASCIIWhitespace(headerFirstFast(r.Header, "Origin"))
		if origin != "" && isSameOrigin(origin, r) {
			var originSlice []string
			if cached := originCache.Load(); cached != nil && cached.origin == origin {
				originSlice = cached.slice
			} else {
				originSlice = []string{origin}
				originCache.Store(&cachedOriginHeader{origin: origin, slice: originSlice})
			}
			h := w.Header()
			h["Access-Control-Allow-Origin"] = originSlice
			h["Access-Control-Allow-Credentials"] = corsAllowCredentialsHeader
			h["Vary"] = corsVaryOriginHeader
			h["Access-Control-Allow-Methods"] = corsAllowMethodsHeader
			h["Access-Control-Allow-Headers"] = corsAllowHeadersHeader
			h["Access-Control-Expose-Headers"] = corsExposeHeadersHeader
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type pooledJSONEncoder struct {
	buf bytes.Buffer
	enc *json.Encoder
}

var jsonEncPool = sync.Pool{
	New: func() any {
		p := &pooledJSONEncoder{}
		p.buf.Grow(1024)
		p.enc = json.NewEncoder(&p.buf)
		return p
	},
}

// queryParamFast extracts the first value for key from a URL RawQuery without
// allocating a url.Values map on the common ASCII fast path.
func queryParamFast(rawQuery, key string) string {
	if rawQuery == "" || key == "" {
		return ""
	}
	for len(rawQuery) > 0 {
		var pair string
		if amp := strings.IndexByte(rawQuery, '&'); amp >= 0 {
			pair = rawQuery[:amp]
			rawQuery = rawQuery[amp+1:]
		} else {
			pair = rawQuery
			rawQuery = ""
		}
		if pair == "" {
			continue
		}
		k := pair
		v := ""
		if eq := strings.IndexByte(pair, '='); eq >= 0 {
			k = pair[:eq]
			v = pair[eq+1:]
		}
		if strings.IndexAny(k, "%+") >= 0 {
			if unesc, err := url.QueryUnescape(k); err == nil {
				k = unesc
			}
		}
		if k != key {
			continue
		}
		if strings.IndexAny(v, "%+") >= 0 {
			if unesc, err := url.QueryUnescape(v); err == nil {
				return unesc
			}
		}
		return v
	}
	return ""
}

var (
	jsonContentTypeHeader        = []string{"application/json; charset=utf-8"}
	jpegContentTypeHeader        = []string{"image/jpeg"}
	octetStreamContentTypeHeader = []string{"application/octet-stream"}
	noStoreCacheControlHeader    = []string{"no-store"}
	healthzOKJSON                = []byte(`{"ok":true}`)
	healthzOKCLHeader            = []string{"11"}
	smallContentLengthHeaders    [4096][]string
)

func init() {
	for i := range smallContentLengthHeaders {
		smallContentLengthHeaders[i] = []string{strconv.Itoa(i)}
	}
}

func contentLengthHeader(n int) []string {
	if n >= 0 && n < len(smallContentLengthHeaders) {
		return smallContentLengthHeaders[n]
	}
	return []string{strconv.Itoa(n)}
}

func writePreEncodedJSON(w http.ResponseWriter, status int, raw []byte) {
	writePreEncodedJSONWithLength(w, status, raw, contentLengthHeader(len(raw)))
}

func writePreEncodedJSONWithLength(w http.ResponseWriter, status int, raw []byte, clHeader []string) {
	h := w.Header()
	h["Content-Type"] = jsonContentTypeHeader
	h["Content-Length"] = clHeader
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	p := jsonEncPool.Get().(*pooledJSONEncoder)
	p.buf.Reset()
	err := p.enc.Encode(v)
	if err != nil {
		if p.buf.Cap() <= 64<<10 {
			p.buf.Reset()
			jsonEncPool.Put(p)
		}
		w.Header()["Content-Type"] = jsonContentTypeHeader
		w.WriteHeader(status)
		return
	}
	b := p.buf.Bytes()
	h := w.Header()
	h["Content-Type"] = jsonContentTypeHeader
	h["Content-Length"] = contentLengthHeader(len(b))
	w.WriteHeader(status)
	_, _ = w.Write(b)
	if p.buf.Cap() <= 64<<10 {
		p.buf.Reset()
		jsonEncPool.Put(p)
	}
}

type errorResponse struct {
	Error string `json:"error"`
}

type codeErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeCodeError(w http.ResponseWriter, status int, code, msg string) {
	if len(code)+len(msg) <= 200 && isSimpleJSONString(msg) && isSimpleJSONString(code) {
		bp := errorBufPool.Get().(*[]byte)
		b := append((*bp)[:0], `{"error":"`...)
		b = append(b, msg...)
		b = append(b, `","code":"`...)
		b = append(b, code...)
		b = append(b, "\"}\n"...)
		writePreEncodedJSON(w, status, b)
		*bp = b[:0]
		errorBufPool.Put(bp)
		return
	}
	writeJSON(w, status, codeErrorResponse{Error: msg, Code: code})
}

func writeFileAtomic(path, tmpPattern string, data []byte, syncFile bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, tmpPattern)
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if syncFile {
		if err := tmp.Sync(); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

var errorBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 256)
		return &b
	},
}

func isSimpleJSONString(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c >= 0x7f || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			return false
		}
	}
	return true
}

func writeError(w http.ResponseWriter, status int, msg string) {
	if len(msg) <= 220 && isSimpleJSONString(msg) {
		bp := errorBufPool.Get().(*[]byte)
		b := append((*bp)[:0], `{"error":"`...)
		b = append(b, msg...)
		b = append(b, "\"}\n"...)
		writePreEncodedJSON(w, status, b)
		*bp = b[:0]
		errorBufPool.Put(bp)
		return
	}
	writeJSON(w, status, errorResponse{Error: msg})
}

const maxJSONBodyBytes = 2 << 20

var jsonReadBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 512)
		return &b
	},
}

func decodeJSON(r *http.Request, dst any, allowEmpty bool) error {
	if r.Body == nil {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is required")
	}
	defer r.Body.Close()

	// Fast path: read typical small JSON bodies into a pooled 512B scratch slice
	// to avoid allocating json.Decoder's internal buffer and scanner state per request.
	bp := jsonReadBufPool.Get().(*[]byte)
	buf := *bp
	defer jsonReadBufPool.Put(bp)

	var data []byte
	total := 0
	for {
		n, err := r.Body.Read(buf[total:])
		total += n
		if err == io.EOF {
			data = buf[:total]
			break
		}
		if err != nil {
			return err
		}
		if total == len(buf) {
			overflowBuf := acquirePairingBodyBuf()
			defer releasePairingBodyBuf(overflowBuf)
			overflowBuf.Write(buf[:total])
			if readErr := readLimitedBodyIntoBuf(overflowBuf, r.Body, int64(maxJSONBodyBytes-total)); readErr != nil {
				return readErr
			}
			data = overflowBuf.Bytes()
			break
		}
	}

	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		if allowEmpty {
			return nil
		}
		return io.EOF
	}
	return json.Unmarshal(trimmed, dst)
}
