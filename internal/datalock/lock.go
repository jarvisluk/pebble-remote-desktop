package datalock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// LockFileName is the OS-level exclusive lock file placed in a daemon's dataDir.
	LockFileName = "daemon.lock"

	// DefaultWaitTimeout is the bounded handoff wait during daemon restarts.
	DefaultWaitTimeout = 5 * time.Second

	// DefaultPollInterval is the polling interval while waiting for a departing daemon.
	DefaultPollInterval = 50 * time.Millisecond
)

// ErrLocked reports that another live process currently holds the dataDir lock.
var ErrLocked = errors.New("data directory is already locked by another process")

// Options configures Acquire behavior.
type Options struct {
	// WaitTimeout bounds how long Acquire retries when ErrLocked is observed
	// (e.g. during graceful restart handoff). Zero means a single non-blocking try.
	WaitTimeout time.Duration

	// PollInterval controls retry cadence when WaitTimeout > 0.
	// Defaults to DefaultPollInterval.
	PollInterval time.Duration

	// Label is optional diagnostic metadata written into the lock file (e.g. "daemon", "wails", "update-cli").
	Label string
}

// Lock represents an acquired OS-level exclusive lock on <dataDir>/daemon.lock.
// The lock remains held until Release/Close is called or the process exits.
type Lock struct {
	path      string
	file      *os.File
	closeOnce sync.Once
}

// Path returns the full path of the lock file.
func (l *Lock) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Close releases the OS-level exclusive lock and closes the underlying descriptor.
// The lock file itself is intentionally left on disk to avoid the Unix unlink/flock race.
func (l *Lock) Close() error {
	if l == nil {
		return nil
	}
	var closeErr error
	l.closeOnce.Do(func() {
		if l.file != nil {
			unlockErr := unlockFile(l.file)
			fErr := l.file.Close()
			l.file = nil
			if unlockErr != nil {
				closeErr = unlockErr
			} else {
				closeErr = fErr
			}
		}
	})
	return closeErr
}

// Acquire acquires an exclusive OS-level lock on <dir>/daemon.lock.
// It is strictly fail-closed: invalid paths, mkdir/open failures, and lock errors
// always return a non-nil error.
func Acquire(dir string, opts Options) (*Lock, error) {
	return AcquireContext(context.Background(), dir, opts)
}

// AcquireContext acquires an exclusive OS-level lock on <dir>/daemon.lock,
// retrying up to opts.WaitTimeout when another process currently holds the lock.
func AcquireContext(ctx context.Context, dir string, opts Options) (*Lock, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" {
		return nil, errors.New("data directory path is empty")
	}
	if err := os.MkdirAll(cleanDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory %q: %w", cleanDir, err)
	}

	lockPath := filepath.Join(cleanDir, LockFileName)
	poll := opts.PollInterval
	if poll <= 0 {
		poll = DefaultPollInterval
	}

	var deadline time.Time
	if opts.WaitTimeout > 0 {
		deadline = time.Now().Add(opts.WaitTimeout)
	}

	for {
		lock, err := tryAcquireOnce(lockPath, opts.Label)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, ErrLocked) {
			return nil, err
		}
		if deadline.IsZero() || !time.Now().Before(deadline) {
			holder := readHolderSummary(lockPath)
			if holder != "" {
				return nil, fmt.Errorf("%w (%s): %s", ErrLocked, lockPath, holder)
			}
			return nil, fmt.Errorf("%w (%s)", ErrLocked, lockPath)
		}
		remaining := time.Until(deadline)
		sleepFor := poll
		if remaining < sleepFor {
			sleepFor = remaining
		}
		timer := time.NewTimer(sleepFor)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// TryAcquire performs a single non-blocking lock attempt on <dir>/daemon.lock.
func TryAcquire(dir, label string) (*Lock, error) {
	return Acquire(dir, Options{WaitTimeout: 0, Label: label})
}

// IsLocked reports whether <dir>/daemon.lock currently exists and is held by another live process.
// It never creates the directory or lock file if they do not already exist.
func IsLocked(dir string) bool {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" {
		return false
	}
	lockPath := filepath.Join(cleanDir, LockFileName)
	f, err := os.OpenFile(lockPath, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()

	if err := tryLockFile(f); err != nil {
		return errors.Is(err, ErrLocked)
	}
	_ = unlockFile(f)
	return false
}

func tryAcquireOnce(lockPath, label string) (*Lock, error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file %q: %w", lockPath, err)
	}
	if err := tryLockFile(f); err != nil {
		_ = f.Close()
		if errors.Is(err, ErrLocked) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("lock file %q: %w", lockPath, err)
	}

	writeHolderMetadata(f, label)
	return &Lock{
		path: lockPath,
		file: f,
	}, nil
}

func writeHolderMetadata(f *os.File, label string) {
	if f == nil {
		return
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = "daemon"
	}
	meta := fmt.Sprintf("pid=%d label=%s startedAt=%s\n", os.Getpid(), label, time.Now().UTC().Format(time.RFC3339))
	_ = f.Truncate(0)
	_, _ = f.Seek(0, 0)
	_, _ = f.WriteString(meta)
	_ = f.Sync()
}

func readHolderSummary(lockPath string) string {
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(raw))
	if len(line) > 160 {
		line = line[:160]
	}
	return line
}
