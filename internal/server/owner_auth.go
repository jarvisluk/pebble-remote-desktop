package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/jarvisluk/pebble-kit/pairing"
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
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": err.Error(),
			"code":  pairing.OwnerAuthErrorCode(err),
		})
		return false
	}
	return true
}
