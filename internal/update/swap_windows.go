//go:build windows

package update

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/jarvisluk/pebble-kit/procutil"
)

// ScheduleWindowsBinarySwap launches a detached cmd.exe helper that waits for pid to exit,
// rotates targetPath to .bak, moves stagedPath into place, relaunches targetPath, and deletes itself.
func ScheduleWindowsBinarySwap(targetPath, stagedPath string, pid int) (backupPath string, err error) {
	return scheduleWindowsBinarySwapWithOpts(targetPath, stagedPath, pid, true)
}

func stageWindowsBinaryLocally(targetPath, stagedPath string) (string, error) {
	dir := filepath.Dir(targetPath)
	localStage := filepath.Join(dir, "."+filepath.Base(targetPath)+".new")
	if filepath.Clean(stagedPath) == filepath.Clean(localStage) {
		return localStage, nil
	}
	_ = os.Remove(localStage)
	if err := os.Rename(stagedPath, localStage); err == nil {
		return localStage, nil
	}
	src, err := os.Open(stagedPath)
	if err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("open staged binary: %v", err), Err: err}
	}
	defer src.Close()
	dst, err := os.OpenFile(localStage, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", &CheckError{Code: ErrCodeNotWritable, Message: fmt.Sprintf("stage binary in target dir: %v", err), Err: err}
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("copy staged binary: %v", err), Err: err}
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("close staged binary: %v", err), Err: err}
	}
	return localStage, nil
}

func scheduleWindowsBinarySwapWithOpts(targetPath, stagedPath string, pid int, relaunch bool) (backupPath string, err error) {
	backupPath = targetPath + ".bak"
	markerPath := targetPath + ".updating"

	localStage, err := stageWindowsBinaryLocally(targetPath, stagedPath)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(markerPath, []byte("pending\n"), 0o600); err != nil {
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeNotWritable, Message: fmt.Sprintf("write rollback marker: %v", err), Err: err}
	}

	script, err := buildWindowsSwapScript(targetPath, localStage, backupPath, markerPath, pid, relaunch)
	if err != nil {
		_ = os.Remove(markerPath)
		_ = os.Remove(localStage)
		return "", err
	}

	batFile, err := os.CreateTemp("", "pebble-win-swap-*.bat")
	if err != nil {
		_ = os.Remove(markerPath)
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("create windows swap helper: %v", err), Err: err}
	}
	batPath := batFile.Name()
	if _, err := batFile.WriteString(script); err != nil {
		_ = batFile.Close()
		_ = os.Remove(batPath)
		_ = os.Remove(markerPath)
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	if err := batFile.Close(); err != nil {
		_ = os.Remove(batPath)
		_ = os.Remove(markerPath)
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}

	// /D disables AutoRun registry commands; `call` prevents cmd.exe /C from stripping quotes
	// around batPath when %TEMP% contains spaces or special characters.
	cmd := exec.Command("cmd.exe", "/D", "/C", "call", batPath)
	procutil.HideWindowNoConsole(cmd)
	if cmd.SysProcAttr != nil {
		cmd.SysProcAttr.CreationFlags |= syscall.CREATE_NEW_PROCESS_GROUP
	}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(batPath)
		_ = os.Remove(markerPath)
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("launch windows swap helper: %v", err), Err: err}
	}
	_ = cmd.Process.Release()
	return backupPath, nil
}
