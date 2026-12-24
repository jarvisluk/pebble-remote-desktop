package update

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jarvisluk/pebble-kit/procutil"
)

const (
	InstallKindBinary    = "binary"
	InstallKindAppBundle = "app_bundle"
	InstallKindGoRun     = "go_run"
)

// InstallTarget describes where and whether self-update can replace the running executable.
type InstallTarget struct {
	Path      string
	Kind      string
	Supported bool
	Reason    string
}

// AppBundleRoot returns the enclosing .app directory path if p sits inside "<Name>.app/Contents/MacOS/...".
func AppBundleRoot(p string) (string, bool) {
	cleaned := filepath.Clean(strings.TrimSpace(p))
	const marker = ".app/Contents/MacOS/"
	idx := strings.Index(filepath.ToSlash(cleaned), marker)
	if idx < 0 {
		return "", false
	}
	slash := filepath.ToSlash(cleaned)
	appRoot := slash[:idx+len(".app")]
	if appRoot == ".app" {
		return "", false
	}
	return filepath.FromSlash(appRoot), true
}

// DetectInstallTarget inspects overridePath (or os.Executable()) and checks writability.
func DetectInstallTarget(overridePath string) InstallTarget {
	p := strings.TrimSpace(overridePath)
	if p == "" {
		if env := strings.TrimSpace(os.Getenv("PEBBLE_SELF_UPDATE_TARGET")); env != "" {
			p = env
		}
	}
	if p == "" {
		exe, err := os.Executable()
		if err != nil {
			return InstallTarget{Supported: false, Reason: fmt.Sprintf("unable to locate executable: %v", err)}
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		p = exe
	}
	if strings.Contains(p, "go-build") {
		return InstallTarget{Path: p, Kind: InstallKindGoRun, Supported: false, Reason: "running via go run"}
	}
	if appRoot, ok := AppBundleRoot(p); ok && runtime.GOOS == "darwin" {
		parent := filepath.Dir(appRoot)
		if !isDirWritable(parent) {
			return InstallTarget{Path: appRoot, Kind: InstallKindAppBundle, Supported: false, Reason: "app bundle parent directory is not writable"}
		}
		return InstallTarget{Path: appRoot, Kind: InstallKindAppBundle, Supported: true}
	}
	dir := filepath.Dir(p)
	if !isDirWritable(dir) {
		return InstallTarget{Path: p, Kind: InstallKindBinary, Supported: false, Reason: "install directory is not writable"}
	}
	return InstallTarget{Path: p, Kind: InstallKindBinary, Supported: true}
}

// ExtractAppBundleFromZip extracts a macOS .app bundle zip into destDir,
// preventing zip-slip path traversal and preserving executable bits.
func ExtractAppBundleFromZip(zipPath, destDir string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("open app bundle zip: %v", err), Err: err}
	}
	defer zr.Close()

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	cleanDest := absDest + string(os.PathSeparator)

	var appRootName string
	for _, f := range zr.File {
		name := filepath.Clean(strings.TrimPrefix(f.Name, "/"))
		if name == "." || name == "" {
			continue
		}
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			return "", &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("unsafe zip entry path %q", f.Name)}
		}
		target := filepath.Join(absDest, name)
		if !strings.HasPrefix(target+string(os.PathSeparator), cleanDest) && target != absDest {
			return "", &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("zip entry escapes dest dir: %q", f.Name)}
		}
		if appRootName == "" {
			parts := strings.Split(filepath.ToSlash(name), "/")
			if len(parts) > 0 && strings.HasSuffix(parts[0], ".app") {
				appRootName = parts[0]
			}
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, f.Mode().Perm()|0o755); err != nil {
				return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
			}
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
			}
			linkBytes, err := io.ReadAll(io.LimitReader(rc, 4096))
			_ = rc.Close()
			if err != nil {
				return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
			}
			linkTarget := string(linkBytes)
			if filepath.IsAbs(linkTarget) {
				return "", &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("unsafe absolute symlink in zip: %q", linkTarget)}
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), linkTarget))
			if !strings.HasPrefix(resolved+string(os.PathSeparator), cleanDest) && resolved != absDest {
				return "", &CheckError{Code: ErrCodeInvalidResponse, Message: fmt.Sprintf("symlink escapes bundle root: %q", linkTarget)}
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
			}
			_ = os.Remove(target)
			if err := os.Symlink(linkTarget, target); err != nil {
				return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
		}
		rc, err := f.Open()
		if err != nil {
			return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return "", &CheckError{Code: ErrCodeApplyFailed, Message: copyErr.Error(), Err: copyErr}
		}
		if closeErr != nil {
			return "", &CheckError{Code: ErrCodeApplyFailed, Message: closeErr.Error(), Err: closeErr}
		}
	}
	if appRootName == "" {
		return "", &CheckError{Code: ErrCodeInvalidResponse, Message: "zip archive does not contain a .app bundle"}
	}
	return filepath.Join(absDest, appRootName), nil
}

// ScheduleAppBundleSwap writes and launches a detached macOS helper script that waits for pid
// to exit, atomically swaps targetAppPath with stagedAppPath keeping a .bak backup, relaunches
// via `open -g`, and cleans up the helper script.
func ScheduleAppBundleSwap(targetAppPath, stagedAppPath string, pid int) (backupPath string, err error) {
	backupPath = targetAppPath + ".bak"
	scriptFile, err := os.CreateTemp("", "pebble-app-swap-*.sh")
	if err != nil {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("create swap helper: %v", err), Err: err}
	}
	scriptPath := scriptFile.Name()
	script := fmt.Sprintf(`#!/bin/sh
set -e
PID=%d
TARGET=%s
STAGED=%s
BACKUP=%s
SELF=%s
WAITS=0
MAX_WAITS=300
while kill -0 "$PID" 2>/dev/null; do
  WAITS=$((WAITS + 1))
  if [ "$WAITS" -ge "$MAX_WAITS" ]; then
    rm -f "$SELF"
    exit 1
  fi
  sleep 0.2
done
rm -rf "$BACKUP"
TRIES=0
MAX_TRIES=10
until mv "$TARGET" "$BACKUP" 2>/dev/null; do
  TRIES=$((TRIES + 1))
  if [ "$TRIES" -ge "$MAX_TRIES" ]; then
    rm -f "$SELF"
    exit 1
  fi
  sleep 0.5
done
TRIES=0
until mv "$STAGED" "$TARGET" 2>/dev/null; do
  TRIES=$((TRIES + 1))
  if [ "$TRIES" -ge "$MAX_TRIES" ]; then
    mv "$BACKUP" "$TARGET" 2>/dev/null || true
    rm -f "$SELF"
    exit 1
  fi
  sleep 0.5
done
/usr/bin/open -g "$TARGET" >/dev/null 2>&1 || true
rm -f "$SELF"
`, pid, shellQuote(targetAppPath), shellQuote(stagedAppPath), shellQuote(backupPath), shellQuote(scriptPath))
	if _, err := scriptFile.WriteString(script); err != nil {
		_ = scriptFile.Close()
		_ = os.Remove(scriptPath)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	if err := scriptFile.Chmod(0o700); err != nil {
		_ = scriptFile.Close()
		_ = os.Remove(scriptPath)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	if err := scriptFile.Close(); err != nil {
		_ = os.Remove(scriptPath)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	cmd := exec.Command("/bin/sh", scriptPath)
	procutil.HideWindow(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.Remove(scriptPath)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("launch swap helper: %v", err), Err: err}
	}
	_ = cmd.Process.Release()
	return backupPath, nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func isDirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".pebble-update-writecheck-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// AtomicSwapBinary replaces targetPath with stagedPath atomically, keeping a .bak copy
// and creating a rollback sentinel file until the new binary calls MarkUpdateHealthy.
func AtomicSwapBinary(targetPath, stagedPath string) (backupPath string, err error) {
	backupPath = targetPath + ".bak"
	markerPath := targetPath + ".updating"
	dir := filepath.Dir(targetPath)

	// Stage into the target directory so rename stays on the same filesystem.
	localStage := filepath.Join(dir, "."+filepath.Base(targetPath)+".new")
	if stagedPath != localStage {
		data, rErr := os.ReadFile(stagedPath)
		if rErr != nil {
			return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("read staged binary: %v", rErr), Err: rErr}
		}
		if wErr := os.WriteFile(localStage, data, 0o755); wErr != nil {
			return "", &CheckError{Code: ErrCodeNotWritable, Message: fmt.Sprintf("stage binary in target dir: %v", wErr), Err: wErr}
		}
	}
	if err := os.Chmod(localStage, 0o755); err != nil && runtime.GOOS != "windows" {
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}

	_ = os.Remove(backupPath)
	if err := os.WriteFile(markerPath, []byte("pending\n"), 0o600); err != nil {
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeNotWritable, Message: fmt.Sprintf("write rollback marker: %v", err), Err: err}
	}
	if err := os.Rename(targetPath, backupPath); err != nil {
		_ = os.Remove(localStage)
		_ = os.Remove(markerPath)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("backup current binary: %v", err), Err: err}
	}
	if err := os.Rename(localStage, targetPath); err != nil {
		// Restore original immediately.
		_ = os.Rename(backupPath, targetPath)
		_ = os.Remove(markerPath)
		_ = os.Remove(localStage)
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("swap staged binary into place: %v", err), Err: err}
	}
	return backupPath, nil
}

// RollbackFromBackup restores targetPath from targetPath+".bak" if present.
func RollbackFromBackup(targetPath string) error {
	backupPath := targetPath + ".bak"
	markerPath := targetPath + ".updating"
	if _, err := os.Stat(backupPath); err != nil {
		return err
	}
	if err := os.Rename(backupPath, targetPath); err != nil {
		return err
	}
	_ = os.Remove(markerPath)
	return nil
}

// MarkUpdateHealthy clears the rollback marker after the new binary boots cleanly.
func MarkUpdateHealthy(targetPath string) {
	_ = os.Remove(targetPath + ".updating")
}

// CleanupStaleBackup removes leftover .bak files when no rollback marker is active.
func CleanupStaleBackup(targetPath string) {
	if strings.TrimSpace(targetPath) == "" {
		return
	}
	if _, err := os.Stat(targetPath + ".updating"); err == nil {
		// Update has not been marked healthy yet; keep .bak for crash rollback.
		return
	}
	_ = os.Remove(targetPath + ".bak")
}

// HasPendingRollback reports whether an unverified update marker exists with a .bak file.
func HasPendingRollback(targetPath string) bool {
	if _, err := os.Stat(targetPath + ".updating"); err != nil {
		return false
	}
	_, err := os.Stat(targetPath + ".bak")
	return err == nil
}
