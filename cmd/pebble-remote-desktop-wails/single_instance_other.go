//go:build !unix && !windows

package main

import "os"

func tryLockSingleInstanceFile(f *os.File) error {
	_ = f
	return nil
}

func unlockSingleInstanceFile(f *os.File) error {
	_ = f
	return nil
}

func allowForegroundForPID(pid int) {
	_ = pid
}
