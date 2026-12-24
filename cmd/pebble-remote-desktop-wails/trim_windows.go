//go:build windows

package main

import "syscall"

var (
	modKernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProcess       = modKernel32.NewProc("GetCurrentProcess")
	procSetProcessWorkingSetSz  = modKernel32.NewProc("SetProcessWorkingSetSize")
)

// trimProcessWorkingSet asks Windows to release unused working-set pages for
// the Wails host process when the window is hibernated in the system tray.
func trimProcessWorkingSet() {
	handle, _, _ := procGetCurrentProcess.Call()
	if handle == 0 {
		return
	}
	const trimAll = ^uintptr(0)
	_, _, _ = procSetProcessWorkingSetSz.Call(handle, trimAll, trimAll)
}
