//go:build !darwin || !cgo

package server

import (
	"context"
	"crypto/subtle"
	"os"
	"strings"
)

func verifyPlatformOwnerAuth(ctx context.Context, _ string, hostPIN string) error {
	if err := ctx.Err(); err != nil {
		return ErrOwnerAuthCancelled
	}
	expected := strings.TrimSpace(hostPIN)
	if expected == "" {
		expected = strings.TrimSpace(os.Getenv("PEBBLE_OWNER_PIN"))
	}
	if expected == "" {
		expected = strings.TrimSpace(os.Getenv("PEBBLE_HOST_PIN"))
	}
	if expected == "" {
		// Fail-closed when no host owner authentication mechanism is configured.
		return ErrOwnerAuthUnavailable
	}
	provided := strings.TrimSpace(requestHostPINFromContext(ctx))
	if provided == "" {
		return ErrOwnerAuthFailed
	}
	if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		return ErrOwnerAuthFailed
	}
	return nil
}
