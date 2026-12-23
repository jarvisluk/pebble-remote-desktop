package main

import (
	"path/filepath"
	"testing"
)

func TestShouldPublishLocalSessionToken(t *testing.T) {
	defaultDir := t.TempDir()
	isolatedDir := t.TempDir()

	cases := []struct {
		name           string
		boundAddr      string
		stateDir       string
		defaultAddr    string
		defaultDataDir string
		want           bool
	}{
		{
			name:           "primary 0.0.0.0:7890 in default dir",
			boundAddr:      "0.0.0.0:7890",
			stateDir:       defaultDir,
			defaultAddr:    "127.0.0.1:7890",
			defaultDataDir: defaultDir,
			want:           true,
		},
		{
			name:           "primary ipv6 wildcard in default dir",
			boundAddr:      "[::]:7890",
			stateDir:       defaultDir,
			defaultAddr:    "127.0.0.1:7890",
			defaultDataDir: defaultDir,
			want:           true,
		},
		{
			name:           "primary loopback with trailing slash in default dir",
			boundAddr:      "127.0.0.1:7890",
			stateDir:       defaultDir + string(filepath.Separator),
			defaultAddr:    "0.0.0.0:7890",
			defaultDataDir: defaultDir,
			want:           true,
		},
		{
			name:           "secondary port in default dir must not overwrite live token",
			boundAddr:      "127.0.0.1:17890",
			stateDir:       defaultDir,
			defaultAddr:    "127.0.0.1:7890",
			defaultDataDir: defaultDir,
			want:           false,
		},
		{
			name:           "ephemeral port in default dir must not overwrite live token",
			boundAddr:      "[::]:54321",
			stateDir:       defaultDir,
			defaultAddr:    "0.0.0.0:7890",
			defaultDataDir: defaultDir,
			want:           false,
		},
		{
			name:           "secondary port in isolated temp dir may publish",
			boundAddr:      "127.0.0.1:54321",
			stateDir:       isolatedDir,
			defaultAddr:    "0.0.0.0:7890",
			defaultDataDir: defaultDir,
			want:           true,
		},
		{
			name:           "empty state dir never publishes",
			boundAddr:      "127.0.0.1:7890",
			stateDir:       "",
			defaultAddr:    "127.0.0.1:7890",
			defaultDataDir: defaultDir,
			want:           false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldPublishLocalSessionToken(tc.boundAddr, tc.stateDir, tc.defaultAddr, tc.defaultDataDir)
			if got != tc.want {
				t.Fatalf("shouldPublishLocalSessionToken(%q, %q, %q, %q) = %v, want %v",
					tc.boundAddr, tc.stateDir, tc.defaultAddr, tc.defaultDataDir, got, tc.want)
			}
		})
	}
}
