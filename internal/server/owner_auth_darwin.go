//go:build darwin && cgo

package server

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework LocalAuthentication -framework Foundation
#include <stddef.h>
#include <stdlib.h>

int pebbleVerifyDeviceOwnerAuth(const char *reasonUTF8, char *errBuf, size_t errBufLen);
*/
import "C"

import (
	"context"
	"fmt"
	"strings"
	"unsafe"
)

func verifyPlatformOwnerAuth(ctx context.Context, reason string, _ string) error {
	if err := ctx.Err(); err != nil {
		return ErrOwnerAuthCancelled
	}

	cReason := C.CString(reason)
	defer C.free(unsafe.Pointer(cReason))

	var errBuf [512]C.char
	rc := C.pebbleVerifyDeviceOwnerAuth(cReason, &errBuf[0], C.size_t(len(errBuf)))
	if rc == 0 {
		return nil
	}

	detail := strings.TrimSpace(C.GoString(&errBuf[0]))
	switch rc {
	case -2:
		if detail != "" {
			return fmt.Errorf("%w: %s", ErrOwnerAuthUnavailable, detail)
		}
		return ErrOwnerAuthUnavailable
	case -3:
		if detail != "" {
			return fmt.Errorf("%w: %s", ErrOwnerAuthCancelled, detail)
		}
		return ErrOwnerAuthCancelled
	default:
		if detail != "" {
			return fmt.Errorf("%w: %s", ErrOwnerAuthFailed, detail)
		}
		return ErrOwnerAuthFailed
	}
}
