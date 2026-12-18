package server

import (
	"hash/fnv"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

const maxInMemoryStaticAssetBytes = 8 << 20

var (
	staticImmutableCacheHeader = []string{"public, max-age=31536000, immutable"}
	staticNoCacheHeader        = []string{"no-cache"}
)

type staticAssetMeta struct {
	etagHeader          []string
	etag                string
	cacheHeader         []string
	contentTypeHeader   []string
	contentLengthHeader []string
	data                []byte
	hasData             bool
}

type staticAssetHandler struct {
	fileServer http.Handler
	meta       map[string]staticAssetMeta
}

// newStaticAssetHandler wraps an embedded static UI filesystem with precomputed
// ETags, in-memory 200 OK serving, zero-allocation 304 Not Modified fast-path
// handling, and immutable Cache-Control headers for Vite-fingerprinted /assets/* bundles.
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
		var (
			data    []byte
			hasData bool
			hashVal uint64
			size    int64
		)
		info, statErr := d.Info()
		if statErr == nil && info.Size() <= maxInMemoryStaticAssetBytes {
			raw, readErr := io.ReadAll(f)
			_ = f.Close()
			if readErr != nil {
				return nil
			}
			hasher := fnv.New64a()
			_, _ = hasher.Write(raw)
			hashVal = hasher.Sum64()
			size = int64(len(raw))
			data = raw
			hasData = true
		} else {
			hasher := fnv.New64a()
			n, copyErr := io.Copy(hasher, f)
			_ = f.Close()
			if copyErr != nil {
				return nil
			}
			hashVal = hasher.Sum64()
			size = n
		}

		var etagBuf [40]byte
		b := etagBuf[:0]
		b = append(b, '"')
		b = strconv.AppendUint(b, hashVal, 16)
		b = append(b, '-')
		b = strconv.AppendInt(b, size, 16)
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
		if hasData {
			ct := mime.TypeByExtension(path.Ext(cleanPath))
			if ct == "" {
				ct = http.DetectContentType(data)
			}
			m.contentTypeHeader = []string{ct}
			m.contentLengthHeader = contentLengthHeader(len(data))
			m.data = data
			m.hasData = true
		}
		if cleanPath == "/index.html" {
			// Serve "/" directly from memory while delegating "/index.html" to
			// http.FileServer to preserve its canonical redirect to "./".
			h.meta["/"] = m
			m.data = nil
			m.hasData = false
			h.meta[cleanPath] = m
		} else {
			h.meta[cleanPath] = m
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
			if m.hasData &&
				len(r.Header["Range"]) == 0 &&
				len(r.Header["If-Modified-Since"]) == 0 &&
				len(r.Header["If-Range"]) == 0 {
				hdr["Content-Type"] = m.contentTypeHeader
				hdr["Content-Length"] = m.contentLengthHeader
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = w.Write(m.data)
				}
				return
			}
		}
	}
	h.fileServer.ServeHTTP(w, r)
}
