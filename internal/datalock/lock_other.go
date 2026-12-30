//go:build !unix && !windows

package datalock

import (
	"errors"
	"os"
)

func tryLockFile(f *os.File) error {
	if f == nil {
		return errors.New("nil lock file")
	}
	return errors.New("exclusive file locking is unsupported on this platform")
}

func unlockFile(f *os.File) error {
	_ = f
	return nil
}
