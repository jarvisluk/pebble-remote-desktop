package webcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate repo root containing go.mod")
		}
		dir = parent
	}
}

func TestWebNoExternalFontLinks(t *testing.T) {
	root := repoRoot(t)
	webDir := filepath.Join(root, "web")
	if _, err := os.Stat(webDir); os.IsNotExist(err) {
		t.Skip("web/ directory not yet present in this branch")
	}

	forbidden := []string{
		"fonts.googleapis.com",
		"fonts.gstatic.com",
		"use.typekit.net",
	}
	err := filepath.WalkDir(webDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".html" && ext != ".css" && ext != ".ts" && ext != ".tsx" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content := string(raw)
		for _, needle := range forbidden {
			if strings.Contains(content, needle) {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s references forbidden external font host %q (DESIGN.md requires system font stack)", rel, needle)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk web/: %v", err)
	}
}
