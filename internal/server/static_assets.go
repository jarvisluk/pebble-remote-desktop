package server

import (
	"hash/fnv"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

var (
	staticImmutableCacheHeader = []string{"public, max-age=31536000, immutable"}
	staticNoCacheHeader        = []string{"no-cache"}
)

type staticAssetMeta struct {
	etagHeader  []string
	etag        string
	cacheHeader []string
}

type staticAssetHandler struct {
	fileServer http.Handler
	meta       map[string]staticAssetMeta
}

// newStaticAssetHandler wraps an embedded static UI filesystem with precomputed
// ETags, zero-allocation 304 Not Modified fast-path handling, and immutable
// Cache-Control headers for Vite-fingerprinted /assets/* bundles.
func newStaticAssetHandler(fsys fs.FS) http.Handler {
	h := &staticAssetHandler{
		fileServer: http.FileServer(http.FS(fsys)),
		meta:       make(map[string]staticAssetMeta, 32),
	}
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		f, openErr := fsys.Open(p)
		if openErr != nil {
			return nil
		}
		hasher := fnv.New64a()
		n, copyErr := io.Copy(hasher, f)
		_ = f.Close()
		if copyErr != nil {
			return nil
		}
		var etagBuf [40]byte
		b := etagBuf[:0]
		b = append(b, '"')
		b = strconv.AppendUint(b, hasher.Sum64(), 16)
		b = append(b, '-')
		b = strconv.AppendInt(b, n, 16)
		b = append(b, '"')
		etag := string(b)

		cleanPath := "/" + strings.TrimPrefix(path.Clean(p), "/")
		cacheHdr := staticNoCacheHeader
		if isImmutableStaticAssetPath(cleanPath) {
			cacheHdr = staticImmutableCacheHeader
		}
		m := staticAssetMeta{
			etagHeader:  []string{etag},
			etag:        etag,
			cacheHeader: cacheHdr,
		}
		h.meta[cleanPath] = m
		if cleanPath == "/index.html" {
			h.meta["/"] = m
		}
		return nil
	})
	return h
}

func isImmutableStaticAssetPath(cleanPath string) bool {
	return strings.HasPrefix(cleanPath, "/assets/")
}

func ifNoneMatchMatches(inm, etag string) bool {
	if inm == "" || etag == "" {
		return false
	}
	if inm == etag {
		return true
	}
	// Handle weak ETag prefix (W/"...") or comma-separated ETag lists.
	for len(inm) > 0 {
		var part string
		if idx := strings.IndexByte(inm, ','); idx >= 0 {
			part = inm[:idx]
			inm = inm[idx+1:]
		} else {
			part = inm
			inm = ""
		}
		part = trimASCIIWhitespace(part)
		if part == "*" || part == etag {
			return true
		}
		if len(part) > 2 && part[0] == 'W' && part[1] == '/' && part[2:] == etag {
			return true
		}
	}
	return false
}

func (h *staticAssetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		reqPath := r.URL.Path
		if reqPath == "" {
			reqPath = "/"
		}
		if m, ok := h.meta[reqPath]; ok {
			hdr := w.Header()
			hdr["Cache-Control"] = m.cacheHeader
			hdr["Etag"] = m.etagHeader
			if vals := r.Header["If-None-Match"]; len(vals) > 0 && ifNoneMatchMatches(vals[0], m.etag) {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
	}
	h.fileServer.ServeHTTP(w, r)
}
