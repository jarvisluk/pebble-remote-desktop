package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jarvisluk/pebble-kit/guest"
	"github.com/jarvisluk/pebble-kit/rendezvous"
	"github.com/jarvisluk/pebble-remote-desktop/internal/guestguard"
)

const (
	defaultGuestTTLSeconds = 600
	maxGuestTTLSeconds     = 3600
)

type guestHostState struct {
	mu                 sync.Mutex
	clock              func() time.Time
	session            *guest.Session
	ownerGuard         *guestguard.OwnerPriorityGuard
	rendezvousClient   *rendezvous.Client
	onReleaseModifiers atomic.Pointer[func()]
	releaseCount       atomic.Int64

	sessionID     string
	assistCode    string
	formattedCode string
	inviteURL     string
	inviteSecret  []byte
	sasCode       string
	formattedSAS  string
	requestedCaps guest.CapabilityMask
	mode          guest.ModeFlag
	expiresAt     time.Time
	startedAt           time.Time
	killed              bool
	lastTicketID        string
	rendezvousHostToken string
}

func newGuestHostState() *guestHostState {
	g := &guestHostState{
		clock: time.Now,
	}
	releaseFn := func() {
		g.releaseAllModifiers()
	}
	g.session = guest.NewSession(guest.SessionConfig{
		Clock:              g.now,
		OnReleaseModifiers: releaseFn,
	})
	g.ownerGuard = guestguard.NewOwnerPriorityGuard(guestguard.OwnerPriorityConfig{
		Clock:              g.now,
		OnReleaseModifiers: releaseFn,
	})
	return g
}

func (g *guestHostState) now() time.Time {
	if g.clock != nil {
		return g.clock()
	}
	return time.Now()
}

func (g *guestHostState) releaseAllModifiers() {
	g.releaseCount.Add(1)
	if ptr := g.onReleaseModifiers.Load(); ptr != nil && *ptr != nil {
		(*ptr)()
	}
}

func (g *guestHostState) zeroizeLocalSecretsLocked() {
	for i := range g.inviteSecret {
		g.inviteSecret[i] = 0
	}
	g.inviteSecret = nil
	g.assistCode = ""
	g.formattedCode = ""
	g.inviteURL = ""
	g.rendezvousHostToken = ""
}

func (g *guestHostState) setRendezvousClient(c *rendezvous.Client) {
	g.mu.Lock()
	g.rendezvousClient = c
	g.mu.Unlock()
}

func (g *guestHostState) getRendezvousClient() *rendezvous.Client {
	g.mu.Lock()
	c := g.rendezvousClient
	g.mu.Unlock()
	return c
}

func (g *guestHostState) setOnReleaseModifiers(fn func()) {
	if fn == nil {
		g.onReleaseModifiers.Store(nil)
		return
	}
	g.onReleaseModifiers.Store(&fn)
}

type guestCapabilitiesJSON struct {
	View           bool   `json:"view"`
	AllowInput     bool   `json:"allow_input"`
	AllowClipboard bool   `json:"allow_clipboard"`
	AllowAudio     bool   `json:"allow_audio"`
	RelayOnly      bool   `json:"relay_only"`
	Mask           uint32 `json:"mask"`
}

func capabilitiesFromMask(mask guest.CapabilityMask) guestCapabilitiesJSON {
	return guestCapabilitiesJSON{
		View:           mask.Has(guest.CapView),
		AllowInput:     mask.Has(guest.CapInput),
		AllowClipboard: mask.Has(guest.CapClipboardGuestToHost),
		AllowAudio:     mask.Has(guest.CapAudio),
		RelayOnly:      mask.Has(guest.CapRelayOnly),
		Mask:           uint32(mask),
	}
}

type guestSessionResponse struct {
	SessionID                string                `json:"session_id,omitempty"`
	State                    string                `json:"state"`
	AssistCode               string                `json:"assist_code,omitempty"`
	FormattedCode            string                `json:"formatted_code,omitempty"`
	InviteURL                string                `json:"invite_url,omitempty"`
	SASCode                  string                `json:"sas_code,omitempty"`
	FormattedSAS             string                `json:"formatted_sas,omitempty"`
	Capabilities             guestCapabilitiesJSON `json:"capabilities"`
	ExpiresAt                string                `json:"expires_at,omitempty"`
	TTLSec                   int                   `json:"ttl_sec,omitempty"`
	RemainingSec             int                   `json:"remaining_sec"`
	ActiveDurationSec        int                   `json:"active_duration_sec"`
	FailedAttempts           int                   `json:"failed_attempts"`
	MaxFailedAttempts        int                   `json:"max_failed_attempts"`
	PausedInput              bool                  `json:"paused_input"`
	ScreenBlackout           bool                  `json:"screen_blackout"`
	OwnerPriorityPreempted   bool                  `json:"owner_priority_preempted"`
	OwnerPriorityRemainingMS int64                 `json:"owner_priority_remaining_ms"`
	Killed                   bool                  `json:"killed"`
	ReleaseModifiersCount    int64                 `json:"release_modifiers_count"`
	ReconnectTicketIssued    bool                  `json:"reconnect_ticket_issued,omitempty"`
	RendezvousConfigured     bool                  `json:"rendezvous_configured,omitempty"`
	Code                     string                `json:"code,omitempty"`
	Error                    string                `json:"error,omitempty"`
}

type guestErrorResponse struct {
	Code              string `json:"code"`
	Error             string `json:"error"`
	FailedAttempts    int    `json:"failed_attempts,omitempty"`
	RemainingAttempts int    `json:"remaining_attempts,omitempty"`
}

func writeGuestError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, guestErrorResponse{
		Code:  code,
		Error: msg,
	})
}

func (g *guestHostState) snapshotLocked(now time.Time) guestSessionResponse {
	state := g.session.State()
	caps := g.session.GrantedCapabilities()
	if state == guest.StateWaiting || state == guest.StateHandshaking || state == guest.StatePendingApproval {
		caps = g.requestedCaps
	}

	resp := guestSessionResponse{
		SessionID:                g.sessionID,
		State:                    state.String(),
		Capabilities:             capabilitiesFromMask(caps),
		FailedAttempts:           g.session.FailedAttempts(),
		MaxFailedAttempts:        guest.MaxFailedAttempts,
		PausedInput:              g.ownerGuard.IsPausedInput(),
		ScreenBlackout:           g.ownerGuard.IsScreenBlackout(),
		OwnerPriorityPreempted:   g.ownerGuard.IsPreempted(),
		OwnerPriorityRemainingMS: g.ownerGuard.RemainingPreempt().Milliseconds(),
		Killed:                   g.killed || g.ownerGuard.IsKilled(),
		ReleaseModifiersCount:    g.releaseCount.Load(),
		ReconnectTicketIssued:    g.lastTicketID != "",
		RendezvousConfigured:     g.rendezvousClient != nil,
	}

	if state == guest.StateWaiting {
		resp.AssistCode = g.assistCode
		resp.FormattedCode = g.formattedCode
		resp.InviteURL = g.inviteURL
		if !g.expiresAt.IsZero() {
			resp.ExpiresAt = g.expiresAt.UTC().Format(time.RFC3339)
			rem := int(g.expiresAt.Sub(now).Seconds())
			if rem < 0 {
				rem = 0
			}
			resp.RemainingSec = rem
		}
	}

	if state != guest.StateIdle && state != guest.StateClosed {
		resp.SASCode = g.sasCode
		resp.FormattedSAS = g.formattedSAS
	}

	if !g.startedAt.IsZero() && (state == guest.StateActive || state == guest.StatePausedInput || state == guest.StateBlackout) {
		dur := int(now.Sub(g.startedAt).Seconds())
		if dur < 0 {
			dur = 0
		}
		resp.ActiveDurationSec = dur
	}

	return resp
}

func generateGuestSessionID() (string, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "gs_" + hex.EncodeToString(buf[:]), nil
}

func generateRandomSessionKeys(sasCode string) (*guest.SessionKeys, error) {
	makeKey := func() ([]byte, error) {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		return b, nil
	}
	sendKey, err := makeKey()
	if err != nil {
		return nil, err
	}
	recvKey, err := makeKey()
	if err != nil {
		return nil, err
	}
	confirmHost, err := makeKey()
	if err != nil {
		return nil, err
	}
	confirmGuest, err := makeKey()
	if err != nil {
		return nil, err
	}
	reconnectKey, err := makeKey()
	if err != nil {
		return nil, err
	}
	return &guest.SessionKeys{
		SendKey:         sendKey,
		RecvKey:         recvKey,
		ConfirmHostMAC:  confirmHost,
		ConfirmGuestMAC: confirmGuest,
		ReconnectKey:    reconnectKey,
		SAS:             sasCode,
	}, nil
}

func (s *Server) guestBaseURL(r *http.Request) string {
	return strings.TrimRight(s.bestReachableHostURL(r), "/") + "/guest"
}

func (s *Server) handleGuestSessionCreate(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
		return
	}
	var body struct {
		AllowInput     bool   `json:"allow_input"`
		AllowClipboard bool   `json:"allow_clipboard"`
		AllowAudio     bool   `json:"allow_audio"`
		RelayOnly      bool   `json:"relay_only"`
		TTLSec         int    `json:"ttl_sec"`
		Mode           string `json:"mode"`
	}
	if err := decodeJSON(r, &body, true); err != nil {
		writeGuestError(w, http.StatusBadRequest, guest.CodeInvalid, "invalid json body")
		return
	}

	ttlSec := body.TTLSec
	if ttlSec <= 0 {
		ttlSec = defaultGuestTTLSeconds
	}
	if ttlSec > maxGuestTTLSeconds {
		ttlSec = maxGuestTTLSeconds
	}

	mode := guest.ModeWeb
	switch strings.ToLower(strings.TrimSpace(body.Mode)) {
	case "", "web":
		mode = guest.ModeWeb
	case "app":
		mode = guest.ModeApp
	default:
		writeGuestError(w, http.StatusBadRequest, guest.CodeInvalid, "invalid guest mode")
		return
	}

	caps := guest.DefaultCapabilities()
	if body.AllowInput {
		caps |= guest.CapInput
	}
	if body.AllowClipboard {
		caps |= guest.CapClipboardGuestToHost
	}
	if body.AllowAudio {
		caps |= guest.CapAudio
	}
	if body.RelayOnly {
		caps |= guest.CapRelayOnly
	}

	var (
		assistCode          string
		sessionID           string
		rendezvousHostToken string
	)
	if rvClient := s.guestState.getRendezvousClient(); rvClient != nil {
		rvCtx, rvCancel := context.WithTimeout(r.Context(), 3*time.Second)
		rvResp, rvErr := rvClient.CreateSession(rvCtx, rendezvous.CreateSessionRequest{
			TTLSec: ttlSec,
		})
		rvCancel()
		if rvErr == nil && rvResp != nil && strings.TrimSpace(rvResp.AssistCode) != "" && strings.TrimSpace(rvResp.SessionID) != "" {
			assistCode = strings.TrimSpace(rvResp.AssistCode)
			sessionID = strings.TrimSpace(rvResp.SessionID)
			rendezvousHostToken = strings.TrimSpace(rvResp.HostToken)
		}
	}
	if assistCode == "" {
		var err error
		assistCode, err = guest.GenerateAssistCode()
		if err != nil {
			writeGuestError(w, http.StatusInternalServerError, guest.CodeInvalid, "failed to generate assist code")
			return
		}
	}
	formattedCode, err := guest.FormatAssistCode(assistCode)
	if err != nil {
		writeGuestError(w, http.StatusInternalServerError, guest.CodeInvalid, "failed to format assist code")
		return
	}
	secret, err := guest.GenerateInviteSecret(0)
	if err != nil {
		writeGuestError(w, http.StatusInternalServerError, guest.CodeInvalid, "failed to generate invite secret")
		return
	}
	if sessionID == "" {
		sessionID, err = generateGuestSessionID()
		if err != nil {
			writeGuestError(w, http.StatusInternalServerError, guest.CodeInvalid, "failed to generate session id")
			return
		}
	}
	inviteURL, err := guest.BuildInviteURL(s.guestBaseURL(r), sessionID, secret, mode)
	if err != nil {
		writeGuestError(w, http.StatusInternalServerError, guest.CodeInvalid, "failed to build invite url")
		return
	}
	sasCode, err := generateSASCode()
	if err != nil {
		writeGuestError(w, http.StatusInternalServerError, guest.CodeInvalid, "failed to generate sas code")
		return
	}

	ttl := time.Duration(ttlSec) * time.Second
	g := s.guestState
	g.mu.Lock()
	g.zeroizeLocalSecretsLocked()
	g.ownerGuard.ResetKillSwitch()
	g.ownerGuard.SetScreenBlackout(false)
	if err := g.session.StartWaiting(assistCode, ttl); err != nil {
		g.mu.Unlock()
		writeGuestError(w, http.StatusInternalServerError, guest.CodeInvalid, err.Error())
		return
	}
	now := g.now()
	g.sessionID = sessionID
	g.assistCode = assistCode
	g.formattedCode = formattedCode
	g.inviteURL = inviteURL
	g.inviteSecret = secret
	g.rendezvousHostToken = rendezvousHostToken
	g.sasCode = sasCode
	g.formattedSAS = guest.FormatSAS(sasCode)
	g.requestedCaps = caps
	g.mode = mode
	g.expiresAt = now.Add(ttl)
	g.startedAt = time.Time{}
	g.killed = false
	g.lastTicketID = ""
	resp := g.snapshotLocked(now)
	resp.TTLSec = ttlSec
	g.mu.Unlock()

	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGuestSessionGet(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
		return
	}
	g := s.guestState
	_ = g.session.CheckTimeouts()

	g.mu.Lock()
	resp := g.snapshotLocked(g.now())
	g.mu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGuestSessionJoin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AssistCode string `json:"assist_code"`
	}
	if err := decodeJSON(r, &body, false); err != nil {
		writeGuestError(w, http.StatusBadRequest, guest.CodeInvalid, "invalid json body")
		return
	}

	g := s.guestState
	localState := g.session.State()
	if rvClient := g.getRendezvousClient(); (localState == guest.StateIdle || localState == guest.StateClosed) && rvClient != nil {
		rvCtx, rvCancel := context.WithTimeout(r.Context(), 5*time.Second)
		rvResp, rvErr := rvClient.JoinSession(rvCtx, rendezvous.JoinSessionRequest{
			AssistCode: normalizeAssistCodeDigits(body.AssistCode),
		})
		rvCancel()
		if rvErr != nil {
			var apiErr *rendezvous.APIError
			if errors.As(rvErr, &apiErr) {
				switch apiErr.Code {
				case rendezvous.ErrCodeCodeExpired:
					writeGuestError(w, http.StatusGone, guest.CodeExpired, apiErr.Message)
				case rendezvous.ErrCodeRateLimited:
					writeGuestError(w, http.StatusTooManyRequests, guest.CodeRateLimited, apiErr.Message)
				case rendezvous.ErrCodeCodeAlreadyUsed:
					writeGuestError(w, http.StatusConflict, guest.CodeSessionFull, apiErr.Message)
				default:
					writeGuestError(w, http.StatusBadRequest, guest.CodeInvalid, apiErr.Message)
				}
				return
			}
			writeGuestError(w, http.StatusBadGateway, guest.CodeConnTimeout, rvErr.Error())
			return
		}
		rem := int(time.Until(rvResp.ExpiresAt).Seconds())
		if rem < 0 {
			rem = 0
		}
		writeJSON(w, http.StatusOK, guestSessionResponse{
			SessionID:            rvResp.SessionID,
			State:                guest.StateHandshaking.String(),
			Capabilities:         capabilitiesFromMask(guest.DefaultCapabilities()),
			ExpiresAt:            rvResp.ExpiresAt.UTC().Format(time.RFC3339),
			RemainingSec:         rem,
			MaxFailedAttempts:    guest.MaxFailedAttempts,
			RendezvousConfigured: true,
		})
		return
	}

	if err := g.session.VerifyAssistCode(body.AssistCode); err != nil {
		var ge *guest.GuestError
		if errors.As(err, &ge) {
			switch ge.Code {
			case guest.CodeRateLimited:
				g.mu.Lock()
				g.zeroizeLocalSecretsLocked()
				g.sasCode = ""
				g.formattedSAS = ""
				g.mu.Unlock()
				writeJSON(w, http.StatusTooManyRequests, guestErrorResponse{
					Code:              guest.CodeRateLimited,
					Error:             "too many failed assist code attempts",
					FailedAttempts:    g.session.FailedAttempts(),
					RemainingAttempts: 0,
				})
				return
			case guest.CodeExpired:
				g.mu.Lock()
				g.zeroizeLocalSecretsLocked()
				g.mu.Unlock()
				writeGuestError(w, http.StatusGone, guest.CodeExpired, "assist code expired")
				return
			default:
				rem := guest.MaxFailedAttempts - g.session.FailedAttempts()
				if rem < 0 {
					rem = 0
				}
				writeJSON(w, http.StatusBadRequest, guestErrorResponse{
					Code:              guest.CodeInvalid,
					Error:             ge.Message,
					FailedAttempts:    g.session.FailedAttempts(),
					RemainingAttempts: rem,
				})
				return
			}
		}
		writeGuestError(w, http.StatusBadRequest, guest.CodeInvalid, err.Error())
		return
	}

	if err := g.session.BeginHandshake(); err != nil {
		var ge *guest.GuestError
		if errors.As(err, &ge) && ge.Code == guest.CodeExpired {
			g.mu.Lock()
			g.zeroizeLocalSecretsLocked()
			g.mu.Unlock()
			writeGuestError(w, http.StatusGone, guest.CodeExpired, "assist code expired")
			return
		}
		writeGuestError(w, http.StatusConflict, guest.CodeInvalid, err.Error())
		return
	}
	if err := g.session.SetPendingApproval(); err != nil {
		writeGuestError(w, http.StatusConflict, guest.CodeInvalid, err.Error())
		return
	}

	g.mu.Lock()
	resp := g.snapshotLocked(g.now())
	g.mu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGuestSessionApprove(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
		return
	}
	var body struct {
		AllowInput *bool `json:"allow_input"`
	}
	if err := decodeJSON(r, &body, true); err != nil {
		writeGuestError(w, http.StatusBadRequest, guest.CodeInvalid, "invalid json body")
		return
	}

	g := s.guestState
	g.mu.Lock()
	state := g.session.State()
	if state != guest.StatePendingApproval && state != guest.StateHandshaking {
		g.mu.Unlock()
		writeGuestError(w, http.StatusConflict, guest.CodeInvalid, "no guest session pending approval")
		return
	}

	caps := g.requestedCaps
	if body.AllowInput != nil {
		if *body.AllowInput {
			caps |= guest.CapInput
		} else {
			caps &^= guest.CapInput
		}
	}

	keys, err := generateRandomSessionKeys(g.sasCode)
	if err != nil {
		g.mu.Unlock()
		writeGuestError(w, http.StatusInternalServerError, guest.CodeInvalid, "failed to derive session keys")
		return
	}
	if err := g.session.Activate(caps, keys); err != nil {
		keys.Zeroize()
		g.mu.Unlock()
		writeGuestError(w, http.StatusConflict, guest.CodeInvalid, err.Error())
		return
	}

	ticket, err := g.session.IssueReconnectTicket()
	if err == nil && ticket != nil {
		g.lastTicketID = ticket.ID
	}

	g.zeroizeLocalSecretsLocked()
	g.startedAt = g.now()
	g.ownerGuard.SetPausedInput(false)
	g.ownerGuard.SetScreenBlackout(false)
	resp := g.snapshotLocked(g.startedAt)
	g.mu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGuestSessionReject(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
		return
	}
	g := s.guestState
	g.session.Close()

	g.mu.Lock()
	g.zeroizeLocalSecretsLocked()
	g.sasCode = ""
	g.formattedSAS = ""
	g.lastTicketID = ""
	resp := g.snapshotLocked(g.now())
	resp.Code = guest.CodeHostRejected
	resp.Error = "host rejected guest session"
	g.mu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGuestSessionPause(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
		return
	}
	var body struct {
		Paused *bool `json:"paused"`
	}
	if err := decodeJSON(r, &body, true); err != nil {
		writeGuestError(w, http.StatusBadRequest, guest.CodeInvalid, "invalid json body")
		return
	}

	g := s.guestState
	paused := !g.ownerGuard.IsPausedInput()
	if body.Paused != nil {
		paused = *body.Paused
	}

	g.ownerGuard.SetPausedInput(paused)
	if paused {
		if g.session.State() == guest.StateActive {
			_ = g.session.PauseInput()
		}
	} else {
		if g.session.State() == guest.StatePausedInput {
			_ = g.session.Resume()
		}
	}

	g.mu.Lock()
	resp := g.snapshotLocked(g.now())
	g.mu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGuestSessionBlackout(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
		return
	}
	var body struct {
		Blackout *bool `json:"blackout"`
	}
	if err := decodeJSON(r, &body, true); err != nil {
		writeGuestError(w, http.StatusBadRequest, guest.CodeInvalid, "invalid json body")
		return
	}

	g := s.guestState
	blackout := !g.ownerGuard.IsScreenBlackout()
	if body.Blackout != nil {
		blackout = *body.Blackout
	}

	g.ownerGuard.SetScreenBlackout(blackout)
	if blackout {
		st := g.session.State()
		if st == guest.StateActive || st == guest.StatePausedInput {
			_ = g.session.Blackout()
		}
	} else {
		if g.session.State() == guest.StateBlackout {
			_ = g.session.Resume()
			if g.ownerGuard.IsPausedInput() {
				_ = g.session.PauseInput()
			}
		}
	}

	g.mu.Lock()
	resp := g.snapshotLocked(g.now())
	g.mu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGuestSessionKill(w http.ResponseWriter, r *http.Request) {
	if !requireHostSession(w, r) {
		return
	}
	g := s.guestState
	g.ownerGuard.TriggerKillSwitch()
	g.session.KillSwitch()

	g.mu.Lock()
	g.zeroizeLocalSecretsLocked()
	g.sasCode = ""
	g.formattedSAS = ""
	g.lastTicketID = ""
	g.killed = true
	resp := g.snapshotLocked(g.now())
	g.mu.Unlock()

	writeJSON(w, http.StatusOK, resp)
}

func normalizeAssistCodeDigits(raw string) string {
	allClean := true
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z')) {
			allClean = false
			break
		}
	}
	if allClean {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if ch >= 'a' && ch <= 'z' {
			b.WriteByte(ch - ('a' - 'A'))
		} else if (ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'Z') {
			b.WriteByte(ch)
		}
	}
	return b.String()
}
