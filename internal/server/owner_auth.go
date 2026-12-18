package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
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
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "Authorize sensitive host operation"
	}
	if s.ownerAuthFn != nil {
		return s.ownerAuthFn(ctx, reason)
	}
	_, err := pairing.VerifyOwnerWithEnvPINFallback(ctx, nil, pairing.OwnerAuthRequest{
		Reason: reason,
	}, pairing.EnvPINConfig{
		ExplicitPIN: s.hostPIN,
	})
	return err
}

func (s *Server) requireHostOwnerAuth(w http.ResponseWriter, r *http.Request, reason string) bool {
	ctx := pairing.WithOwnerPINFromRequest(r.Context(), r)
	if err := s.verifyHostOwnerAuth(ctx, reason); err != nil {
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
	if tok := strings.TrimSpace(r.Header.Get(ownerAuthTokenHeader)); tok != "" {
		now := time.Now()
		s.ownerAuthMu.Lock()
		exp, ok := s.ownerAuthTokens[tok]
		if ok && now.Before(exp) {
			s.ownerAuthMu.Unlock()
			return true
		}
		if ok {
			delete(s.ownerAuthTokens, tok)
		}
		s.ownerAuthMu.Unlock()
	}

	if !s.requireHostOwnerAuth(w, r, reason) {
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
