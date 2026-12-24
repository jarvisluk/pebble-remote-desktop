//go:build windows

package update

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/jarvisluk/pebble-kit/procutil"
)

// ScheduleWindowsBinarySwap launches a detached cmd.exe helper that waits for pid to exit,
// rotates targetPath to .bak, moves stagedPath into place, relaunches targetPath, and deletes itself.
func ScheduleWindowsBinarySwap(targetPath, stagedPath string, pid int) (backupPath string, err error) {
	backupPath = targetPath + ".bak"
	batFile, err := os.CreateTemp("", "pebble-win-swap-*.bat")
	if err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("create windows swap helper: %v", err), Err: err}
	}
	batPath := batFile.Name()
	script := fmt.Sprintf(`@echo off
setlocal
set PID=%d
set TARGET=%s
set STAGED=%s
set BACKUP=%s
:waitloop
tasklist /FI "PID eq %%PID%%" 2>NUL | find /I "%%PID%%" >NUL
if not errorlevel 1 (
  timeout /t 1 /nobreak >NUL
  goto waitloop
)
if exist "%%BACKUP%%" del /F /Q "%%BACKUP%%" >NUL 2>&1
move /Y "%%TARGET%%" "%%BACKUP%%" >NUL 2>&1
move /Y "%%STAGED%%" "%%TARGET%%" >NUL 2>&1
if errorlevel 1 (
  move /Y "%%BACKUP%%" "%%TARGET%%" >NUL 2>&1
  exit /b 1
)
start "" "%%TARGET%%"
del /F /Q "%%~f0" >NUL 2>&1
`, pid, targetPath, stagedPath, backupPath)
	if _, err := batFile.WriteString(script); err != nil {
		_ = batFile.Close()
		_ = os.Remove(batPath)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	if err := batFile.Close(); err != nil {
		_ = os.Remove(batPath)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	cmd := exec.Command("cmd.exe", "/C", batPath)
	procutil.HideWindowNoConsole(cmd)
	if cmd.SysProcAttr != nil {
		cmd.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP
	}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(batPath)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("launch windows swap helper: %v", err), Err: err}
	}
	_ = cmd.Process.Release()
	return backupPath, nil
}
