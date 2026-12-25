//go:build windows

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

var (
	singleInstanceUser32DLL                = windows.NewLazySystemDLL("user32.dll")
	singleInstanceAllowSetForegroundWindow = singleInstanceUser32DLL.NewProc("AllowSetForegroundWindow")
)

func tryLockSingleInstanceFile(f *os.File) error {
	if f == nil {
		return errors.New("nil lock file")
	}
	var ol windows.Overlapped
	err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&ol,
	)
	if err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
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
	var ol windows.Overlapped
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &ol)
}

func allowForegroundForPID(pid int) {
	if pid <= 0 {
		return
	}
	if err := singleInstanceAllowSetForegroundWindow.Find(); err != nil {
		return
	}
	_, _, _ = singleInstanceAllowSetForegroundWindow.Call(uintptr(uint32(pid)))
}
