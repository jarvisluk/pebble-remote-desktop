package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
)

const largeIOBufSize = 256 * 1024 // 256 KiB

var largeCopyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, largeIOBufSize)
		return &b
	},
}

// DownloadAssetWithFallback downloads an asset trying URL then FallbackURLs,
// verifying the expected SHA-256 digest when provided.
func DownloadAssetWithFallback(
	ctx context.Context,
	client *http.Client,
	asset ReleaseAsset,
	destPath string,
	onProgress func(int),
) error {
	_, _, err := downloadAssetWithFallbackDigest(ctx, client, asset, destPath, onProgress)
	return err
}

func downloadAssetWithFallbackDigest(
	ctx context.Context,
	client *http.Client,
	asset ReleaseAsset,
	destPath string,
	onProgress func(int),
) (gotSHA256 string, written int64, err error) {
	urls := asset.CandidateURLs()
	if len(urls) == 0 {
		return "", 0, &CheckError{Code: ErrCodeNoAsset, Message: "release asset has no download URL"}
	}
	if client == nil {
		client = http.DefaultClient
	}
	expectedSum := strings.ToLower(strings.TrimSpace(asset.SHA256))
	var lastErr error
	for _, rawURL := range urls {
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		sum, n, err := downloadSingleToFile(ctx, client, rawURL, destPath, expectedSum, asset.Size, onProgress)
		if err == nil {
			return sum, n, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
	}
	return "", 0, lastErr
}

type progressHashWriter struct {
	hasher     io.Writer
	total      int64
	written    int64
	lastPct    int
	onProgress func(int)
}

func (p *progressHashWriter) Write(b []byte) (int, error) {
	n := len(b)
	p.written += int64(n)
	if p.onProgress != nil && p.total > 0 {
		pct := int((p.written * 100) / p.total)
		if pct > 100 {
			pct = 100
		}
		if pct != p.lastPct {
			p.lastPct = pct
			p.onProgress(pct)
		}
	}
	return n, nil
}

func downloadSingleToFile(
	ctx context.Context,
	client *http.Client,
	rawURL string,
	destPath string,
	expectedSHA256 string,
	expectedSize int64,
	onProgress func(int),
) (string, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", 0, &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("download failed from %s: %v", rawURL, err), Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("download returned HTTP %d from %s", resp.StatusCode, rawURL)}
	}
	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}

	tmpPath := destPath + ".part"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return "", 0, &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("open temp file: %v", err), Err: err}
	}
	committed := false
	defer func() {
		if !committed {
			_ = f.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	var src io.Reader = io.TeeReader(resp.Body, hasher)
	if onProgress != nil && total > 0 {
		src = io.TeeReader(src, &progressHashWriter{total: total, lastPct: -1, onProgress: onProgress})
	}
	bufPtr := largeCopyBufPool.Get().(*[]byte)
	written, copyErr := io.CopyBuffer(f, src, *bufPtr)
	largeCopyBufPool.Put(bufPtr)
	if copyErr != nil {
		return "", 0, &CheckError{Code: ErrCodeNetwork, Message: copyErr.Error(), Err: copyErr}
	}
	if err := f.Sync(); err != nil {
		return "", 0, &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	if err := f.Close(); err != nil {
		return "", 0, &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	gotSum := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA256 != "" && gotSum != expectedSHA256 {
		return "", 0, &CheckError{
			Code:    ErrCodeChecksumMismatch,
			Message: fmt.Sprintf("SHA-256 mismatch: expected %s, got %s", expectedSHA256, gotSum),
		}
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", 0, &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	committed = true
	if onProgress != nil {
		onProgress(100)
	}
	return gotSum, written, nil
}
