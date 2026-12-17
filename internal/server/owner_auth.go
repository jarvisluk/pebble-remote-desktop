package server

import (
	"context"
	"errors"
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

const (
	ownerPINHeader = "X-Pebble-Owner-PIN"
	hostPINHeader  = "X-Pebble-Host-PIN"
)

// OwnerAuthFunc verifies physical/OS presence of the host owner (Touch ID, macOS login password, or host PIN).
type OwnerAuthFunc func(ctx context.Context, reason string) error

type hostPINContextKey struct{}

func withRequestHostPIN(ctx context.Context, pin string) context.Context {
	trimmed := strings.TrimSpace(pin)
	if trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, hostPINContextKey{}, trimmed)
}

func requestHostPINFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(hostPINContextKey{}).(string)
	return v
}

func extractRequestOwnerPIN(r *http.Request) string {
	if pin := strings.TrimSpace(r.Header.Get(ownerPINHeader)); pin != "" {
		return pin
	}
	return strings.TrimSpace(r.Header.Get(hostPINHeader))
}

func (s *Server) verifyHostOwnerAuth(ctx context.Context, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "Authorize sensitive host operation"
	}
	if s.ownerAuthFn != nil {
		return s.ownerAuthFn(ctx, reason)
	}
	return verifyPlatformOwnerAuth(ctx, reason, s.hostPIN)
}

func (s *Server) requireHostOwnerAuth(w http.ResponseWriter, r *http.Request, reason string) bool {
	ctx := withRequestHostPIN(r.Context(), extractRequestOwnerPIN(r))
	if err := s.verifyHostOwnerAuth(ctx, reason); err != nil {
		code := "owner_auth_failed"
		switch {
		case errors.Is(err, ErrOwnerAuthCancelled):
			code = "owner_auth_cancelled"
		case errors.Is(err, ErrOwnerAuthUnavailable):
			code = "owner_auth_unavailable"
		}
		writeJSON(w, http.StatusForbidden, map[string]any{
			"error": err.Error(),
			"code":  code,
		})
		return false
	}
	return true
}
