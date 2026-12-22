package archcheck

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jarvisluk/pebble-kit/checkkit"
	"github.com/jarvisluk/pebble-remote-desktop/internal/server"
)

func TestPlatformCapabilityManifest(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	caps := checkkit.DefaultDualAppCapabilities()

	var lines []string
	for _, spec := range []struct {
		rel   string
		isIOS bool
	}{
		{"apps/apple/PebbleRemoteDesktop/Info-iOS.plist", true},
		{"apps/apple/PebbleRemoteDesktop/Info-macOS.plist", false},
	} {
		findings, err := checkkit.CheckAppleInfoPlistCapabilities(filepath.Join(root, spec.rel), caps.Apple, spec.isIOS)
		if err != nil {
			t.Fatalf("check %s: %v", spec.rel, err)
		}
		for _, f := range findings {
			lines = append(lines, f.String())
		}
	}

	mFindings, err := checkkit.CheckAndroidManifestCapabilities(
		filepath.Join(root, "apps/android/app/src/main/AndroidManifest.xml"),
		caps.Android,
	)
	if err != nil {
		t.Fatalf("check AndroidManifest.xml: %v", err)
	}
	for _, f := range mFindings {
		lines = append(lines, f.String())
	}

	if len(lines) > 0 {
		t.Fatalf("dual-app platform capability violations:\n%s", strings.Join(lines, "\n"))
	}
}

func TestDaemonOpsContract(t *testing.T) {
	t.Parallel()
	caps := checkkit.DefaultDualAppCapabilities()
	srv := server.New(server.Config{})
	findings := checkkit.CheckHealthzHandler(srv.Handler(), caps.Daemon)
	if len(findings) > 0 {
		var lines []string
		for _, f := range findings {
			lines = append(lines, f.String())
		}
		t.Fatalf("daemon ops contract violations:\n%s", strings.Join(lines, "\n"))
	}
}
