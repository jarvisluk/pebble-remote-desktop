package ui

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var rawDist embed.FS

// Assets is the embedded Web UI filesystem with SPA route fallback.
// It implements fs.SubFS so legacy callers probing fs.Sub(Assets, "static")
// transparently resolve to the built dist/ root.
var Assets fs.FS = newSPAFS()

type spaFS struct {
	dist fs.FS
}

func newSPAFS() spaFS {
	sub, err := fs.Sub(rawDist, "dist")
	if err != nil {
		panic("ui: failed to initialize embedded dist filesystem: " + err.Error())
	}
	return spaFS{dist: sub}
}

func (s spaFS) Open(name string) (fs.File, error) {
	cleaned := strings.TrimPrefix(path.Clean("/"+name), "/")
	if cleaned == "" || cleaned == "." {
		return s.dist.Open(".")
	}
	f, err := s.dist.Open(cleaned)
	if err == nil {
		return f, nil
	}
	// SPA fallback for client-side routes (no file extension in last path segment).
	if errors.Is(err, fs.ErrNotExist) && !strings.Contains(path.Base(cleaned), ".") {
		return s.dist.Open("index.html")
	}
	return nil, err
}

func (s spaFS) Sub(dir string) (fs.FS, error) {
	cleaned := strings.Trim(strings.TrimSpace(dir), "/")
	if cleaned == "" || cleaned == "." || cleaned == "static" || cleaned == "dist" {
		return s, nil
	}
	return fs.Sub(s.dist, cleaned)
}

// Handler returns an http.Handler serving the embedded SPA static UI.
func Handler() http.Handler {
	return http.FileServer(http.FS(Assets))
}
