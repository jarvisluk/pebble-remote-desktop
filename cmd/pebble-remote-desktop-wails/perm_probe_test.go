//go:build wails

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jarvisluk/pebble-remote-desktop/internal/testenv"
)

func TestPermProbeSubcommandExitsWithoutTouchingStateDir(t *testing.T) {
	binName := "pebble-remote-desktop-wails"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	bin := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.Command("go", "build", "-tags", "wails", "-o", bin, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build pebble-remote-desktop-wails: %v\n%s", err, out)
	}

	stateDir := t.TempDir()
	localTok := filepath.Join(stateDir, "local-session.token")
	vaultTok := filepath.Join(stateDir, "agent-vault.token")
	origLocal := []byte("original-local-token\n")
	origVault := []byte("original-vault-token\n")
	if err := os.WriteFile(localTok, origLocal, 0o600); err != nil {
		t.Fatalf("seed local-session.token: %v", err)
	}
	if err := os.WriteFile(vaultTok, origVault, 0o600); err != nil {
		t.Fatalf("seed agent-vault.token: %v", err)
	}

	cmd := exec.Command(bin, "__perm-probe")
	cmd.Env = append(testenv.ScrubEnvSlice(os.Environ()), "HOME="+stateDir, "PEBBLE_PERM_PROBE_CHILD=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run __perm-probe: %v\nstdout=%s\nstderr=%s", err, stdout.String(), stderr.String())
	}

	var parsed map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &parsed); err != nil {
		t.Fatalf("__perm-probe output is not valid JSON: %v\noutput=%q", err, stdout.String())
	}

	gotLocal, err := os.ReadFile(localTok)
	if err != nil || !bytes.Equal(gotLocal, origLocal) {
		t.Fatalf("local-session.token mutated: err=%v got=%q want=%q", err, gotLocal, origLocal)
	}
	gotVault, err := os.ReadFile(vaultTok)
	if err != nil || !bytes.Equal(gotVault, origVault) {
		t.Fatalf("agent-vault.token mutated: err=%v got=%q want=%q", err, gotVault, origVault)
	}
}
