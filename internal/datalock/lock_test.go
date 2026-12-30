package datalock

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jarvisluk/pebble-kit/procutil"
)

func TestAcquireExclusivityAndFailClosed(t *testing.T) {
	if _, err := Acquire("", Options{}); err == nil {
		t.Fatalf("expected empty dir to fail-closed")
	}

	// File blocking dataDir creation must fail-closed.
	tmp := t.TempDir()
	blocker := filepath.Join(tmp, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(blocker, Options{}); err == nil {
		t.Fatalf("expected non-directory path to fail-closed")
	}

	// IsLocked must not create non-existent directory or lock file.
	missingDir := filepath.Join(tmp, "does-not-exist")
	if IsLocked(missingDir) {
		t.Fatalf("expected IsLocked(missingDir) == false")
	}
	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatalf("IsLocked must not create missingDir, stat err=%v", err)
	}

	dataDir := filepath.Join(tmp, "data")
	lock1, err := TryAcquire(dataDir, "primary")
	if err != nil {
		t.Fatalf("TryAcquire primary failed: %v", err)
	}
	defer func() { _ = lock1.Close() }()

	if !IsLocked(dataDir) {
		t.Fatalf("expected IsLocked == true while primary holds lock")
	}

	// Second non-blocking acquire on same dataDir must fail with ErrLocked.
	lock2, err := TryAcquire(dataDir, "secondary")
	if !errors.Is(err, ErrLocked) {
		if lock2 != nil {
			_ = lock2.Close()
		}
		t.Fatalf("expected ErrLocked on second TryAcquire, got %v", err)
	}

	// Release primary and verify immediate re-acquisition succeeds.
	if err := lock1.Close(); err != nil {
		t.Fatalf("Close primary: %v", err)
	}
	if IsLocked(dataDir) {
		t.Fatalf("expected IsLocked == false after primary Close")
	}
	// Closing twice must be idempotent.
	if err := lock1.Close(); err != nil {
		t.Fatalf("second Close primary: %v", err)
	}

	lock3, err := TryAcquire(dataDir, "successor")
	if err != nil {
		t.Fatalf("TryAcquire successor after release failed: %v", err)
	}
	_ = lock3.Close()
}

func TestAcquireHandoffWaitSucceedsOnRelease(t *testing.T) {
	dir := t.TempDir()
	lock1, err := TryAcquire(dir, "old-daemon")
	if err != nil {
		t.Fatalf("TryAcquire old-daemon: %v", err)
	}

	releaseDone := make(chan struct{})
	timer := time.AfterFunc(120*time.Millisecond, func() {
		_ = lock1.Close()
		close(releaseDone)
	})
	defer timer.Stop()

	lock2, err := Acquire(dir, Options{
		WaitTimeout:  2 * time.Second,
		PollInterval: 20 * time.Millisecond,
		Label:        "new-daemon",
	})
	if err != nil {
		t.Fatalf("Acquire handoff failed: %v", err)
	}
	defer func() { _ = lock2.Close() }()
	<-releaseDone
}

func TestAcquireTimeoutAndContextCancel(t *testing.T) {
	dir := t.TempDir()
	lock1, err := TryAcquire(dir, "holder")
	if err != nil {
		t.Fatalf("TryAcquire holder: %v", err)
	}
	defer func() { _ = lock1.Close() }()

	_, err = Acquire(dir, Options{
		WaitTimeout:  90 * time.Millisecond,
		PollInterval: 15 * time.Millisecond,
		Label:        "waiter-timeout",
	})
	if !errors.Is(err, ErrLocked) {
		t.Fatalf("expected ErrLocked on timeout, got %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	_, err = AcquireContext(ctx, dir, Options{
		WaitTimeout:  5 * time.Second,
		PollInterval: 15 * time.Millisecond,
		Label:        "waiter-cancel",
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
}

func TestAcquireConcurrentGoroutines(t *testing.T) {
	dir := t.TempDir()
	const workers = 12
	var active atomic.Int32
	var maxActive atomic.Int32

	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			lk, err := Acquire(dir, Options{
				WaitTimeout:  3 * time.Second,
				PollInterval: 5 * time.Millisecond,
				Label:        fmt.Sprintf("worker-%d", idx),
			})
			if err != nil {
				errCh <- err
				return
			}
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			<-time.After(10 * time.Millisecond)
			active.Add(-1)
			if err := lk.Close(); err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent acquire error: %v", err)
	}
	if got := maxActive.Load(); got != 1 {
		t.Fatalf("expected max 1 concurrent holder, observed %d", got)
	}
}

func TestAcquireCrossProcessExclusivity(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=TestDataLockHelperProcess")
	procutil.HideWindow(cmd)
	cmd.Env = append(os.Environ(),
		"PEBBLE_DATALOCK_HELPER=1",
		"PEBBLE_DATALOCK_DIR="+dir,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("StdoutPipe: %v", err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper process: %v", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	lineCh := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		if scanner.Scan() {
			lineCh <- scanner.Text()
		}
		close(lineCh)
	}()

	select {
	case line := <-lineCh:
		if strings.TrimSpace(line) != "LOCKED" {
			t.Fatalf("unexpected helper ready line: %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for helper process to acquire lock")
	}

	if !IsLocked(dir) {
		t.Fatalf("expected IsLocked == true while child process holds lock")
	}
	if lk, err := TryAcquire(dir, "parent"); !errors.Is(err, ErrLocked) {
		if lk != nil {
			_ = lk.Close()
		}
		t.Fatalf("expected ErrLocked while child holds lock, got %v", err)
	}

	// Signal helper to exit cleanly while parent waits for handoff.
	go func() {
		_, _ = fmt.Fprintln(stdin, "release")
		_ = stdin.Close()
	}()

	lk, err := Acquire(dir, Options{
		WaitTimeout:  5 * time.Second,
		PollInterval: 20 * time.Millisecond,
		Label:        "parent-after-handoff",
	})
	if err != nil {
		t.Fatalf("parent Acquire after child release failed: %v", err)
	}
	_ = lk.Close()
	_ = cmd.Wait()
}

func TestDataLockHelperProcess(t *testing.T) {
	if os.Getenv("PEBBLE_DATALOCK_HELPER") != "1" {
		return
	}
	dir := os.Getenv("PEBBLE_DATALOCK_DIR")
	lk, err := TryAcquire(dir, "helper-child")
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper TryAcquire failed: %v\n", err)
		os.Exit(2)
	}
	defer func() { _ = lk.Close() }()
	fmt.Println("LOCKED")
	scanner := bufio.NewScanner(os.Stdin)
	_ = scanner.Scan()
	os.Exit(0)
}
