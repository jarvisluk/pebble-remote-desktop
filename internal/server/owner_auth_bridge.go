package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/pairing"
)

const (
	envOwnerAuthURL      = "PEBBLE_OWNER_AUTH_URL"
	envOwnerAuthToken    = "PEBBLE_OWNER_AUTH_TOKEN"
	envOwnerAuthBridgeID = "PEBBLE_OWNER_AUTH_BRIDGE_ID"

	ownerAuthProofPrefix  = "pebble-owner-auth-v1:"
	ownerAuthBridgeMinTok = 32
	ownerAuthBridgeTimout = 90 * time.Second
)

// Canonical owner-authentication action identifiers shared with native host-app bridges.
const (
	ownerAuthActionApprovePairing            = "approve_pairing"
	ownerAuthActionPullEnroll                = "pull_enroll"
	ownerAuthActionRevokeDevice              = "revoke_device"
	ownerAuthActionVaultReveal               = "vault_reveal"
	ownerAuthActionVaultOTP                  = "vault_otp"
	ownerAuthActionVaultPasskey              = "vault_passkey"
	ownerAuthActionVaultExport               = "vault_export"
	ownerAuthActionAutofillExecute           = "autofill_execute"
	ownerAuthActionEnableBiometricAutofill   = "enable_biometric_autofill"
	ownerAuthActionDisableBiometricAutofill  = "disable_biometric_autofill"
	ownerAuthActionSensitiveOperation        = "sensitive_action"
)

type ownerAuthPrompt struct {
	Action            string `json:"action"`
	DeviceName        string `json:"deviceName,omitempty"`
	TargetName        string `json:"targetName,omitempty"`
	SASCode           string `json:"sasCode,omitempty"`
	Reason            string `json:"reason"`
	AllowSessionCache bool   `json:"allowSessionCache,omitempty"`
}

type ownerAuthBridgeRequest struct {
	Nonce             string `json:"nonce"`
	Action            string `json:"action"`
	DeviceName        string `json:"deviceName,omitempty"`
	TargetName        string `json:"targetName,omitempty"`
	SASCode           string `json:"sasCode,omitempty"`
	Reason            string `json:"reason"`
	AllowSessionCache bool   `json:"allowSessionCache,omitempty"`
}

type ownerAuthBridgeResponse struct {
	Verified bool   `json:"verified"`
	Method   string `json:"method,omitempty"`
	Proof    string `json:"proof,omitempty"`
	Code     string `json:"code,omitempty"`
	Message  string `json:"message,omitempty"`
}

// ownerAuthBridge delegates OS owner authentication (Touch ID / Face ID / system password)
// to the parent native desktop application bundle (e.g. PebbleRemoteDesktop.app) over a
// loopback callback authenticated with a per-launch random token and HMAC-SHA256 challenge proof.
//
// This guarantees macOS LocalAuthentication presents the real Pebble Desktop app name, icon,
// and localized reason instead of the raw sidecar binary name with an EXEC icon, while keeping
// server-side enforcement strictly fail-closed.
type ownerAuthBridge struct {
	endpointURL string
	token       string
	bridgeID    string
	client      *http.Client
}

func isLoopbackBridgeURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

var sharedOwnerAuthBridgeClient = &http.Client{
	Timeout: ownerAuthBridgeTimout,
	Transport: &http.Transport{
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
	},
}

func loadOwnerAuthBridgeFromEnv(getenv func(string) string) *ownerAuthBridge {
	if getenv == nil {
		getenv = os.Getenv
	}
	rawURL := strings.TrimSpace(getenv(envOwnerAuthURL))
	token := strings.TrimSpace(getenv(envOwnerAuthToken))
	bridgeID := strings.TrimSpace(getenv(envOwnerAuthBridgeID))
	if rawURL == "" || len(token) < ownerAuthBridgeMinTok {
		return nil
	}
	if !isLoopbackBridgeURL(rawURL) {
		return nil
	}
	return &ownerAuthBridge{
		endpointURL: rawURL,
		token:       token,
		bridgeID:    bridgeID,
		client:      sharedOwnerAuthBridgeClient,
	}
}

func computeOwnerAuthProof(token, nonce, action string) string {
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write([]byte(ownerAuthProofPrefix))
	_, _ = mac.Write([]byte(nonce))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(action))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifyOwnerAuthProof(token, nonce, action, providedHex string) bool {
	provided, err := hex.DecodeString(strings.TrimSpace(providedHex))
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write([]byte(ownerAuthProofPrefix))
	_, _ = mac.Write([]byte(nonce))
	_, _ = mac.Write([]byte(":"))
	_, _ = mac.Write([]byte(action))
	expected := mac.Sum(nil)
	return hmac.Equal(provided, expected)
}

// Verify invokes the parent native desktop app's owner-auth callback.
//
// Return semantics:
//   - (true, false, nil): owner verified with valid HMAC challenge proof.
//   - (false, false, err): authoritative denial/cancellation/unavailable from the native app
//     (do NOT re-prompt via raw CLI binary).
//   - (false, true, nil): bridge unreachable or dead (e.g. parent app exited); caller should
//     fall back to direct OS verifier / env PIN fallback.
func (b *ownerAuthBridge) Verify(ctx context.Context, prompt ownerAuthPrompt) (verified bool, shouldFallback bool, err error) {
	if b == nil || b.endpointURL == "" || len(b.token) < ownerAuthBridgeMinTok {
		return false, true, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return false, false, &pairing.OwnerAuthError{
			Code:    pairing.ErrCodeOwnerAuthCancelled,
			Message: "owner authentication cancelled",
			Err:     pairing.ErrOwnerAuthCancelled,
		}
	}

	var nonceBytes [32]byte
	if _, randErr := rand.Read(nonceBytes[:]); randErr != nil {
		return false, false, &pairing.OwnerAuthError{
			Code:    pairing.ErrCodeOwnerAuthFailed,
			Message: "failed to generate owner auth nonce",
			Err:     pairing.ErrOwnerAuthFailed,
		}
	}
	nonce := hex.EncodeToString(nonceBytes[:])
	action := strings.TrimSpace(prompt.Action)
	if action == "" {
		action = ownerAuthActionSensitiveOperation
	}

	reqBody, err := json.Marshal(ownerAuthBridgeRequest{
		Nonce:             nonce,
		Action:            action,
		DeviceName:        strings.TrimSpace(prompt.DeviceName),
		TargetName:        strings.TrimSpace(prompt.TargetName),
		SASCode:           strings.TrimSpace(prompt.SASCode),
		Reason:            formatDarwinHIGReason(prompt.Reason),
		AllowSessionCache: prompt.AllowSessionCache,
	})
	if err != nil {
		return false, false, &pairing.OwnerAuthError{
			Code:    pairing.ErrCodeOwnerAuthFailed,
			Message: "failed to encode owner auth request",
			Err:     pairing.ErrOwnerAuthFailed,
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpointURL, bytes.NewReader(reqBody))
	if err != nil {
		return false, true, nil
	}
	httpReq.Header.Set("Authorization", "Bearer "+b.token)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	client := b.client
	if client == nil {
		client = sharedOwnerAuthBridgeClient
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return false, false, &pairing.OwnerAuthError{
				Code:    pairing.ErrCodeOwnerAuthCancelled,
				Message: "owner authentication cancelled",
				Err:     pairing.ErrOwnerAuthCancelled,
			}
		}
		// Parent native app is unreachable (e.g. terminated while sidecar stayed alive).
		return false, true, nil
	}

	if resp.StatusCode != http.StatusOK {
		drainAndCloseBody(resp.Body, 4096)
		return false, true, nil
	}

	var respBuf [512]byte
	rawResp, err := readSmallRequestBody(resp.Body, 16*1024, respBuf[:])
	if err != nil {
		return false, true, nil
	}
	var out ownerAuthBridgeResponse
	if err := json.Unmarshal(rawResp, &out); err != nil {
		return false, true, nil
	}

	if out.Verified {
		if !verifyOwnerAuthProof(b.token, nonce, action, out.Proof) {
			return false, false, &pairing.OwnerAuthError{
				Code:    pairing.ErrCodeOwnerAuthFailed,
				Message: "invalid owner authentication proof",
				Err:     pairing.ErrOwnerAuthFailed,
			}
		}
		return true, false, nil
	}

	msg := strings.TrimSpace(out.Message)
	switch strings.TrimSpace(out.Code) {
	case pairing.ErrCodeOwnerAuthCancelled:
		if msg == "" {
			msg = "owner authentication cancelled"
		}
		return false, false, &pairing.OwnerAuthError{
			Code:    pairing.ErrCodeOwnerAuthCancelled,
			Message: msg,
			Err:     pairing.ErrOwnerAuthCancelled,
		}
	case pairing.ErrCodeOwnerAuthLocked:
		if msg == "" {
			msg = "owner authentication locked"
		}
		return false, false, &pairing.OwnerAuthError{
			Code:    pairing.ErrCodeOwnerAuthLocked,
			Message: msg,
			Err:     pairing.ErrOwnerAuthLocked,
		}
	case pairing.ErrCodeOwnerAuthUnavailable:
		if msg == "" {
			msg = "owner authentication unavailable"
		}
		return false, false, &pairing.OwnerAuthError{
			Code:    pairing.ErrCodeOwnerAuthUnavailable,
			Message: msg,
			Err:     pairing.ErrOwnerAuthUnavailable,
		}
	default:
		if msg == "" {
			msg = "owner authentication failed"
		}
		return false, false, &pairing.OwnerAuthError{
			Code:    pairing.ErrCodeOwnerAuthFailed,
			Message: msg,
			Err:     pairing.ErrOwnerAuthFailed,
		}
	}
}

func trimReasonPunctuation(raw string) string {
	s := strings.TrimSpace(raw)
	for s != "" {
		switch {
		case strings.HasSuffix(s, "."), strings.HasSuffix(s, "!"):
			s = strings.TrimSpace(s[:len(s)-1])
		case strings.HasSuffix(s, "\u3002"):
			s = strings.TrimSpace(strings.TrimSuffix(s, "\u3002"))
		case strings.HasSuffix(s, "\uff01"):
			s = strings.TrimSpace(strings.TrimSuffix(s, "\uff01"))
		default:
			return s
		}
	}
	return s
}

// formatDarwinHIGReason formats a reason phrase for macOS LocalAuthentication, where the
// OS renders "<App> is trying to <reason>." (requires lowercase leading verb phrase and
// no trailing period).
func formatDarwinHIGReason(raw string) string {
	s := trimReasonPunctuation(raw)
	if s == "" {
		return "authorize a sensitive Pebble Desktop action"
	}
	if len(s) >= 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'a' && s[1] <= 'z' {
		return string(s[0]+('a'-'A')) + s[1:]
	}
	return s
}

// formatFallbackOwnerAuthReason adapts the direct OS fallback prompt reason for the host OS:
//   - darwin: Apple HIG lowercase verb phrase without trailing period ("<app> is trying to <reason>.").
//   - windows/linux/other: Branded sentence case ("Pebble Desktop — Approve ...") because Windows
//     Hello / Security dialog displays the reason standalone without an app name header.
func formatFallbackOwnerAuthReason(raw, goos string) string {
	if strings.EqualFold(strings.TrimSpace(goos), "darwin") {
		return formatDarwinHIGReason(raw)
	}
	s := trimReasonPunctuation(raw)
	if s == "" {
		s = "Authorize a sensitive Pebble Desktop action"
	} else if s[0] >= 'a' && s[0] <= 'z' {
		s = string(s[0]-('a'-'A')) + s[1:]
	}
	if !strings.Contains(strings.ToLower(s), "pebble") {
		return "Pebble Desktop — " + s
	}
	return s
}
