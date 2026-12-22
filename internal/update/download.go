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
)

// DownloadAssetWithFallback downloads an asset trying URL then FallbackURLs,
// verifying the expected SHA-256 digest when provided.
func DownloadAssetWithFallback(
	ctx context.Context,
	client *http.Client,
	asset ReleaseAsset,
	destPath string,
	onProgress func(int),
) error {
	urls := asset.CandidateURLs()
	if len(urls) == 0 {
		return &CheckError{Code: ErrCodeNoAsset, Message: "release asset has no download URL"}
	}
	if client == nil {
		client = http.DefaultClient
	}
	expectedSum := strings.ToLower(strings.TrimSpace(asset.SHA256))
	var lastErr error
	for _, rawURL := range urls {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := downloadSingleToFile(ctx, client, rawURL, destPath, expectedSum, asset.Size, onProgress)
		if err == nil {
			return nil
		}
		lastErr = err
		// Do not try fallback if caller cancelled or checksum explicitly failed? Actually fallback URL
		// can be a clean mirror if a CDN served a corrupt response; only stop on context cancellation.
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return lastErr
}

func downloadSingleToFile(
	ctx context.Context,
	client *http.Client,
	rawURL string,
	destPath string,
	expectedSHA256 string,
	expectedSize int64,
	onProgress func(int),
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return &CheckError{Code: ErrCodeNetwork, Message: err.Error(), Err: err}
	}
	resp, err := client.Do(req)
	if err != nil {
		return &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("download failed from %s: %v", rawURL, err), Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &CheckError{Code: ErrCodeNetwork, Message: fmt.Sprintf("download returned HTTP %d from %s", resp.StatusCode, rawURL)}
	}
	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}

	tmpPath := destPath + ".part"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("open temp file: %v", err), Err: err}
	}
	committed := false
	defer func() {
		if !committed {
			_ = f.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	buf := make([]byte, 64*1024)
	var written int64
	lastPct := -1
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				return &CheckError{Code: ErrCodeApplyFailed, Message: fmt.Sprintf("write temp file: %v", wErr), Err: wErr}
			}
			_, _ = hasher.Write(buf[:n])
			written += int64(n)
			if onProgress != nil && total > 0 {
				pct := int((written * 100) / total)
				if pct > 100 {
					pct = 100
				}
				if pct != lastPct {
					lastPct = pct
					onProgress(pct)
				}
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return &CheckError{Code: ErrCodeNetwork, Message: rErr.Error(), Err: rErr}
		}
	}
	if err := f.Sync(); err != nil {
		return &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	if err := f.Close(); err != nil {
		return &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	gotSum := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA256 != "" && gotSum != expectedSHA256 {
		return &CheckError{
			Code:    ErrCodeChecksumMismatch,
			Message: fmt.Sprintf("SHA-256 mismatch: expected %s, got %s", expectedSHA256, gotSum),
		}
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return &CheckError{Code: ErrCodeApplyFailed, Message: err.Error(), Err: err}
	}
	committed = true
	if onProgress != nil {
		onProgress(100)
	}
	return nil
}
