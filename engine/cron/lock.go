package cron

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const lockFileName = ".eino-agent/scheduler.lock"

// LockInfo contains information about who holds the scheduler lock.
type LockInfo struct {
	PID       int
	Timestamp int64
}

// TryAcquireSchedulerLock attempts to acquire the scheduler lock.
// Returns true if the lock was acquired, false if another process holds it.
func TryAcquireSchedulerLock(projectDir string) (bool, error) {
	lockPath := filepath.Join(projectDir, lockFileName)

	// Check existing lock
	if info, err := readLock(lockPath); err == nil {
		if info.PID == os.Getpid() {
			return true, nil
		}
		// Check if the process is still alive
		if isProcessAlive(info.PID) {
			// Lock is held by a live process
			return false, nil
		}
		// Stale lock — process is dead
	}

	// Write our lock
	if err := writeLock(lockPath); err != nil {
		return false, err
	}
	return true, nil
}

// ReleaseSchedulerLock releases the scheduler lock.
func ReleaseSchedulerLock(projectDir string) {
	lockPath := filepath.Join(projectDir, lockFileName)
	_ = os.Remove(lockPath) // best-effort cleanup
}

func readLock(path string) (*LockInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	parts := strings.Fields(strings.TrimSpace(string(data)))
	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid lock format")
	}

	pid, err := strconv.Atoi(parts[0])
	if err != nil {
		return nil, fmt.Errorf("invalid PID in lock: %w", err)
	}

	ts, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid timestamp in lock: %w", err)
	}

	return &LockInfo{PID: pid, Timestamp: ts}, nil
}

func writeLock(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	content := fmt.Sprintf("%d %d", os.Getpid(), time.Now().UnixMilli())
	return os.WriteFile(path, []byte(content), 0o644)
}

func isProcessAlive(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// On Unix, FindProcess always succeeds. Use Signal(0) to test.
	err = process.Signal(os.Signal(nil))
	return err == nil
}
