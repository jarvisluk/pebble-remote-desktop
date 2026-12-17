//go:build darwin && cgo

package server

import (
	"context"

	"github.com/jarvisluk/pebble-kit/pairing"
)

func verifyPlatformOwnerAuth(ctx context.Context, reason string, _ string) error {
	_, err := pairing.DefaultOwnerAuthVerifier().VerifyOwner(ctx, pairing.OwnerAuthRequest{
		Reason: reason,
	})
	return err
}
