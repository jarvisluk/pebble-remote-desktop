package ui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestEmbeddedDistAssets(t *testing.T) {
	htmlBytes, err := fs.ReadFile(Assets, "index.html")
	if err != nil {
		t.Fatalf("failed to read embedded index.html: %v", err)
	}
	html := string(htmlBytes)
	if !strings.Contains(html, "<div id=\"root\"></div>") {
		t.Fatalf("index.html missing React root mount point")
	}

	var hasJS, hasCSS bool
	err = fs.WalkDir(rawDist, "dist", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if strings.HasSuffix(p, ".js") {
			hasJS = true
		}
		if strings.HasSuffix(p, ".css") {
			hasCSS = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded dist: %v", err)
	}
	if !hasJS || !hasCSS {
		if os.Getenv("PEBBLE_REQUIRE_WEB_DIST") != "1" {
			t.Skipf("ui/dist built JS/CSS assets not present (hasJS=%v, hasCSS=%v); run 'make web' or set PEBBLE_REQUIRE_WEB_DIST=1", hasJS, hasCSS)
		}
		t.Fatalf("expected built JS and CSS assets in ui/dist (hasJS=%v, hasCSS=%v)", hasJS, hasCSS)
	}
}

func TestSPASubAndFallbackRouting(t *testing.T) {
	// Verify server.go's fs.Sub(s.uiFS, "static") compatibility
	sub, err := fs.Sub(Assets, "static")
	if err != nil {
		t.Fatalf("fs.Sub(Assets, static) failed: %v", err)
	}
	h := http.FileServer(http.FS(sub))

	for _, route := range []string{"/", "/desktop", "/vault", "/settings"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, route, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", route, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "<div id=\"root\"></div>") {
			t.Fatalf("GET %s did not serve SPA index.html", route)
		}
	}

	// Missing asset with extension must return 404, not index.html
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/assets/nonexistent-bundle.js", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET missing asset status = %d, want 404", rec.Code)
	}
}
