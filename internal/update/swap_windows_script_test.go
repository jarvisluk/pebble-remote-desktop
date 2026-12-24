package update

import (
	"strings"
	"testing"
)

func TestBuildWindowsSwapScriptQuotingAndHeadlessWait(t *testing.T) {
	target := `C:\Program Files (x86)\Pebble & Co\100%Ready\pebble-remote-desktop.exe`
	staged := `C:\Program Files (x86)\Pebble & Co\100%Ready\.pebble-remote-desktop.exe.new`
	backup := target + ".bak"
	marker := target + ".updating"

	script, err := buildWindowsSwapScript(target, staged, backup, marker, 4321, true)
	if err != nil {
		t.Fatalf("buildWindowsSwapScript failed: %v", err)
	}

	if !strings.Contains(script, "\r\n") {
		t.Fatalf("expected CRLF line endings in Windows batch script")
	}
	if strings.Contains(strings.ReplaceAll(script, "\r\n", ""), "\n") {
		t.Fatalf("found bare LF line ending in Windows batch script")
	}
	if strings.Contains(strings.ToLower(script), "timeout ") {
		t.Fatalf("Windows headless batch script must not use timeout.exe (fails under CREATE_NO_WINDOW): %s", script)
	}
	for _, want := range []string{
		`set "PID=4321"`,
		`set "TARGET=C:\Program Files (x86)\Pebble & Co\100%%Ready\pebble-remote-desktop.exe"`,
		`set "STAGED=C:\Program Files (x86)\Pebble & Co\100%%Ready\.pebble-remote-desktop.exe.new"`,
		`set "BACKUP=C:\Program Files (x86)\Pebble & Co\100%%Ready\pebble-remote-desktop.exe.bak"`,
		`set "MARKER=C:\Program Files (x86)\Pebble & Co\100%%Ready\pebble-remote-desktop.exe.updating"`,
		`tasklist /FI "PID eq %PID%" /FO CSV /NH 2>NUL | find ",""%PID%""," >NUL`,
		`ping -n 2 127.0.0.1 >NUL 2>&1`,
		`start "" "%TARGET%"`,
		`del /F /Q "%~f0" >NUL 2>&1`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("generated script missing %q:\n%s", want, script)
		}
	}

	noRelaunch, err := buildWindowsSwapScript(target, staged, backup, marker, 4321, false)
	if err != nil {
		t.Fatalf("buildWindowsSwapScript(relaunch=false) failed: %v", err)
	}
	if strings.Contains(noRelaunch, `start "" "%TARGET%"`) {
		t.Fatalf("expected no relaunch command when relaunch=false:\n%s", noRelaunch)
	}
}

func TestBuildWindowsSwapScriptValidation(t *testing.T) {
	if _, err := buildWindowsSwapScript(`C:\a.exe`, `C:\b.new`, `C:\a.exe.bak`, `C:\a.exe.updating`, 0, true); ErrorCodeOf(err) != ErrCodeApplyFailed {
		t.Fatalf("expected ErrCodeApplyFailed for pid=0, got %v", err)
	}
	for _, bad := range []string{
		"",
		"C:\\bad\npath.exe",
		"C:\\bad\rpath.exe",
		`C:\bad"quote.exe`,
	} {
		if _, err := buildWindowsSwapScript(bad, `C:\b.new`, `C:\a.bak`, `C:\a.upd`, 123, true); ErrorCodeOf(err) != ErrCodeApplyFailed {
			t.Fatalf("expected ErrCodeApplyFailed for bad path %q, got %v", bad, err)
		}
	}
}
