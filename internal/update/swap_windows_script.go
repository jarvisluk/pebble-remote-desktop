package update

import (
	"fmt"
	"strings"
)

func validateWindowsBatchPath(label, p string) error {
	if strings.TrimSpace(p) == "" {
		return &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("empty windows swap %s path", label)}
	}
	if strings.ContainsAny(p, "\r\n\"\x00") {
		return &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("invalid character in windows swap %s path", label)}
	}
	return nil
}

func escapeBatchValue(s string) string {
	return strings.ReplaceAll(s, "%", "%%")
}

// buildWindowsSwapScript generates a headless-safe CRLF Windows batch script that waits for pid
// to exit (using ping instead of timeout, which fails without a console), rotates targetPath to
// backupPath, moves stagedPath into place, optionally relaunches targetPath, and deletes itself.
func buildWindowsSwapScript(targetPath, stagedPath, backupPath, markerPath string, pid int, relaunch bool) (string, error) {
	if pid <= 0 {
		return "", &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("invalid windows swap pid: %d", pid)}
	}
	for _, item := range []struct {
		label string
		path  string
	}{
		{"target", targetPath},
		{"staged", stagedPath},
		{"backup", backupPath},
		{"marker", markerPath},
	} {
		if err := validateWindowsBatchPath(item.label, item.path); err != nil {
			return "", err
		}
	}

	relaunchLine := ""
	if relaunch {
		relaunchLine = `start "" "%TARGET%"` + "\r\n"
	}

	lines := []string{
		"@echo off",
		"setlocal",
		fmt.Sprintf(`set "PID=%d"`, pid),
		fmt.Sprintf(`set "TARGET=%s"`, escapeBatchValue(targetPath)),
		fmt.Sprintf(`set "STAGED=%s"`, escapeBatchValue(stagedPath)),
		fmt.Sprintf(`set "BACKUP=%s"`, escapeBatchValue(backupPath)),
		fmt.Sprintf(`set "MARKER=%s"`, escapeBatchValue(markerPath)),
		"set /a WAITCOUNT=0",
		":waitloop",
		`tasklist /FI "PID eq %PID%" /FO CSV /NH 2>NUL | find ",""%PID%""," >NUL`,
		"if errorlevel 1 goto waitdone",
		"set /a WAITCOUNT+=1",
		"if %WAITCOUNT% GEQ 300 goto swapfail",
		"ping -n 2 127.0.0.1 >NUL 2>&1",
		"goto waitloop",
		":waitdone",
		"set /a RETRIES=0",
		":swaploop",
		`if exist "%BACKUP%" del /F /Q "%BACKUP%" >NUL 2>&1`,
		`if not exist "%TARGET%" goto prepstage`,
		`move /Y "%TARGET%" "%BACKUP%" >NUL 2>&1`,
		"if not errorlevel 1 goto prepstage",
		"set /a RETRIES+=1",
		"if %RETRIES% GEQ 15 goto swapfail",
		"ping -n 2 127.0.0.1 >NUL 2>&1",
		"goto swaploop",
		":prepstage",
		"set /a STAGETRIES=0",
		":movestaged",
		`move /Y "%STAGED%" "%TARGET%" >NUL 2>&1`,
		"if not errorlevel 1 goto swapok",
		"set /a STAGETRIES+=1",
		"if %STAGETRIES% GEQ 15 goto restorebackup",
		"ping -n 2 127.0.0.1 >NUL 2>&1",
		"goto movestaged",
		":swapok",
	}
	script := strings.Join(lines, "\r\n") + "\r\n" + relaunchLine + strings.Join([]string{
		`del /F /Q "%~f0" >NUL 2>&1 & exit /b 0`,
		":restorebackup",
		`if exist "%BACKUP%" move /Y "%BACKUP%" "%TARGET%" >NUL 2>&1`,
		":swapfail",
		`if exist "%MARKER%" del /F /Q "%MARKER%" >NUL 2>&1`,
		`if exist "%STAGED%" del /F /Q "%STAGED%" >NUL 2>&1`,
		`del /F /Q "%~f0" >NUL 2>&1 & exit /b 1`,
	}, "\r\n") + "\r\n"
	return script, nil
}
