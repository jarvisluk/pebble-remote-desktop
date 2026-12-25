//go:build unix

package main

import (
	"errors"
	"os"
	"syscall"
)

func tryLockSingleInstanceFile(f *os.File) error {
	if f == nil {
		return errors.New("nil lock file")
	}
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return errSingleInstanceAlreadyLocked
		}
		return err
	}
	return nil
}

func unlockSingleInstanceFile(f *os.File) error {
	if f == nil {
		return nil
	}
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

func allowForegroundForPID(pid int) {
	_ = pid
}
