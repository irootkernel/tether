//go:build windows

package daemon

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"

	"tether/internal/config"
)

// AcquireLock acquires a non-blocking exclusive LockFileEx lock on lockFile, returning ErrAlreadyRunning if contested.
func AcquireLock(lockFile *os.File) error {
	var ol windows.Overlapped
	err := windows.LockFileEx(
		windows.Handle(lockFile.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&ol,
	)
	if err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return ErrAlreadyRunning
		}
		return fmt.Errorf("LockFileEx %s: %w", lockFile.Name(), err)
	}
	return nil
}

// ReleaseLock releases an exclusive LockFileEx lock held on lockFile.
func ReleaseLock(lockFile *os.File) error {
	var ol windows.Overlapped
	return windows.UnlockFileEx(windows.Handle(lockFile.Fd()), 0, 1, 0, &ol)
}

// IsLockHeldReadOnly checks whether <TETHER_HOME>/run/tether.lock is held exclusively by an active daemon without creating or mutating files.
func IsLockHeldReadOnly(home string) (bool, error) {
	lockPath := config.LockPath(home)
	isLink, err := config.IsReparseOrSymlink(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if isLink {
		return false, fmt.Errorf("lock path %s must be a non-symlink regular file", lockPath)
	}
	fi, err := os.Lstat(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("lock path %s must be a non-symlink regular file", lockPath)
	}
	f, err := os.Open(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer func() { _ = f.Close() }()

	// Request a non-blocking shared lock on the read-only handle: fails with ERROR_LOCK_VIOLATION if held exclusively.
	var ol windows.Overlapped
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ol); err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return true, nil
		}
		return false, err
	}
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &ol)
	return false, nil
}
