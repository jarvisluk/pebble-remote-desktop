package ui

import (
	"io/fs"
	"strings"
	"testing"
)

func TestEmbeddedStaticAssets(t *testing.T) {
	required := []string{
		"static/index.html",
		"static/app.css",
		"static/app.js",
	}

	for _, name := range required {
		data, err := fs.ReadFile(Assets, name)
		if err != nil {
			t.Fatalf("failed to read embedded asset %q: %v", name, err)
		}
		if len(data) == 0 {
			t.Fatalf("embedded asset %q is empty", name)
		}
	}

	htmlBytes, err := fs.ReadFile(Assets, "static/index.html")
	if err != nil {
		t.Fatalf("failed to read index.html: %v", err)
	}
	html := string(htmlBytes)
	if !strings.Contains(html, "app.css") || !strings.Contains(html, "app.js") {
		t.Fatalf("static/index.html must reference app.css and app.js")
	}
}
