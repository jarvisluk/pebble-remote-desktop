package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/jarvisluk/pebble-kit/pairing"
)

const (
	ownerAuthTokenHeader = "X-Pebble-Owner-Auth-Token"
	ownerAuthTokenTTL    = 5 * time.Minute
)

var (
	// ErrOwnerAuthFailed is returned when host owner verification fails.
	ErrOwnerAuthFailed error = pairing.ErrOwnerAuthFailed
	// ErrOwnerAuthUnavailable is returned when no host owner authentication mechanism is configured or available.
	ErrOwnerAuthUnavailable error = pairing.ErrOwnerAuthUnavailable
	// ErrOwnerAuthCancelled is returned when the host owner cancels the authentication prompt.
	ErrOwnerAuthCancelled error = pairing.ErrOwnerAuthCancelled
)

// OwnerAuthFunc verifies physical/OS presence of the host owner (Touch ID, macOS login password, or host PIN).
type OwnerAuthFunc func(ctx context.Context, reason string) error

func (s *Server) verifyHostOwnerAuth(ctx context.Context, reason string) error {
	return s.verifyHostOwnerAuthPrompt(ctx, ownerAuthPrompt{
		Action: ownerAuthActionSensitiveOperation,
		Reason: reason,
	})
}

func (s *Server) verifyHostOwnerAuthPrompt(ctx context.Context, prompt ownerAuthPrompt) error {
	prompt.Reason = strings.TrimSpace(prompt.Reason)
	if prompt.Reason == "" {
		prompt.Reason = "authorize a sensitive Pebble Desktop action"
	}
	if prompt.Action == "" {
		prompt.Action = ownerAuthActionSensitiveOperation
	}
	if s.ownerAuthFn != nil {
		return s.ownerAuthFn(ctx, prompt.Reason)
	}
	if s.ownerAuthBridge != nil {
		verified, shouldFallback, bridgeErr := s.ownerAuthBridge.Verify(ctx, prompt)
		if verified {
			return nil
		}
		if !shouldFallback {
			if errors.Is(bridgeErr, pairing.ErrOwnerAuthUnavailable) {
				if pinErr := pairing.VerifyEnvPIN(pairing.OwnerPINFromContext(ctx), pairing.EnvPINConfig{
					ExplicitPIN: s.hostPIN,
				}); pinErr == nil {
					return nil
				} else if !errors.Is(pinErr, pairing.ErrOwnerAuthUnavailable) {
					return pinErr
				}
			}
			return bridgeErr
		}
	}
	_, err := pairing.VerifyOwnerWithEnvPINFallback(ctx, nil, pairing.OwnerAuthRequest{
		Action:     prompt.Action,
		DeviceName: prompt.DeviceName,
		SASCode:    prompt.SASCode,
		Reason:     formatFallbackOwnerAuthReason(prompt.Reason, runtime.GOOS),
	}, pairing.EnvPINConfig{
		ExplicitPIN: s.hostPIN,
	})
	return err
}

func (s *Server) requireHostOwnerAuth(w http.ResponseWriter, r *http.Request, reason string) bool {
	return s.requireHostOwnerAuthPrompt(w, r, ownerAuthPrompt{
		Action: ownerAuthActionSensitiveOperation,
		Reason: reason,
	})
}

func (s *Server) requireHostOwnerAuthPrompt(w http.ResponseWriter, r *http.Request, prompt ownerAuthPrompt) bool {
	ctx := pairing.WithOwnerPINFromRequest(r.Context(), r)
	if err := s.verifyHostOwnerAuthPrompt(ctx, prompt); err != nil {
		writeCodeError(w, http.StatusForbidden, pairing.OwnerAuthErrorCode(err), err.Error())
		return false
	}
	return true
}

// requireHostOwnerAuthCached enforces host owner verification while supporting a
// short-lived opaque token (X-Pebble-Owner-Auth-Token) so interactive Vault
// reveal / TOTP polling / OTP / Passkey flows do not repeatedly trigger Touch ID
// prompts within a 5-minute window.
func (s *Server) requireHostOwnerAuthCached(w http.ResponseWriter, r *http.Request, reason string) bool {
	return s.requireHostOwnerAuthPromptCached(w, r, ownerAuthPrompt{
		Action:            ownerAuthActionSensitiveOperation,
		Reason:            reason,
		AllowSessionCache: true,
	})
}

func (s *Server) requireHostOwnerAuthPromptCached(w http.ResponseWriter, r *http.Request, prompt ownerAuthPrompt) bool {
	if tok := trimASCIIWhitespace(headerFirstFast(r.Header, ownerAuthTokenHeader)); tok != "" {
		now := time.Now()
		s.ownerAuthMu.RLock()
		exp, ok := s.ownerAuthTokens[tok]
		s.ownerAuthMu.RUnlock()
		if ok && now.Before(exp) {
			return true
		}
		if ok {
			s.ownerAuthMu.Lock()
			if curExp, stillOK := s.ownerAuthTokens[tok]; stillOK && !now.Before(curExp) {
				delete(s.ownerAuthTokens, tok)
			}
			s.ownerAuthMu.Unlock()
		}
	}

	prompt.AllowSessionCache = true
	if !s.requireHostOwnerAuthPrompt(w, r, prompt) {
		return false
	}

	var buf [32]byte
	if _, err := rand.Read(buf[:]); err == nil {
		tok := hex.EncodeToString(buf[:])
		now := time.Now()
		s.ownerAuthMu.Lock()
		if s.ownerAuthTokens == nil {
			s.ownerAuthTokens = make(map[string]time.Time)
		}
		for k, exp := range s.ownerAuthTokens {
			if !now.Before(exp) {
				delete(s.ownerAuthTokens, k)
			}
		}
		s.ownerAuthTokens[tok] = now.Add(ownerAuthTokenTTL)
		s.ownerAuthMu.Unlock()
		w.Header().Set(ownerAuthTokenHeader, tok)
	}
	return true
}
