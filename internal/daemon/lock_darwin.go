//go:build darwin

package daemon

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"tether/internal/config"
)

// AcquireLock acquires a non-blocking exclusive flock on lockFile, returning ErrAlreadyRunning if contested.
func AcquireLock(lockFile *os.File) error {
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return ErrAlreadyRunning
		}
		return fmt.Errorf("flock %s: %w", lockFile.Name(), err)
	}
	return nil
}

// ReleaseLock releases an exclusive flock held on lockFile.
func ReleaseLock(lockFile *os.File) error {
	return syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
}

// IsLockHeldReadOnly checks whether <TETHER_HOME>/run/tether.lock is held by an active daemon without creating or mutating files.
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

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return true, nil
		}
		return false, err
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return false, nil
}
