//go:build darwin

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func SocketPath(home string) string { return filepath.Join(home, "run", "tether.sock") }

// ValidateSocketBudget verifies `<TETHER_HOME>/run/tether.sock` fits within the 103-byte macOS sun_path limit.
func ValidateSocketBudget(home string) (string, int, error) {
	if !filepath.IsAbs(home) {
		return "", 0, fmt.Errorf("tether home must be an absolute path: %q", home)
	}
	sock := SocketPath(filepath.Clean(home))
	n := len([]byte(sock))
	if n > MaxSocketPathBytes {
		return sock, n, fmt.Errorf("socket path %q is %d bytes (exceeds %d-byte macOS sun_path budget)", sock, n, MaxSocketPathBytes)
	}
	return sock, n, nil
}

// SocketBudgetDoctorSummary formats the platform socket-budget doctor check summary and remediation.
func SocketBudgetDoctorSummary(home string) (ok bool, summary string, remediation string) {
	_, sockBytes, err := ValidateSocketBudget(home)
	if err != nil {
		return false, err.Error(), "Set TETHER_HOME to a shorter directory so <TETHER_HOME>/run/tether.sock is <= 103 bytes."
	}
	return true, fmt.Sprintf("resolved socket path is %d bytes (<= %d-byte macOS sun_path limit)", sockBytes, MaxSocketPathBytes), ""
}

// StatePermissionsDoctorSummary formats the passing state.permissions check summary.
func StatePermissionsDoctorSummary(homeExists bool) string {
	if homeExists {
		return "state root and configuration verified (0700/0600, read-only probe)"
	}
	return "state root absent or mode 0700 (read-only probe)"
}

// StatePermissionsDoctorRemediation formats the remediation guidance for failed state.permissions checks.
func StatePermissionsDoctorRemediation(home string) string {
	return fmt.Sprintf("Repair %s permissions (0700 dirs, 0600 files, no symlinks) and validate config.yaml.", home)
}

// VerifySecretFileReadOnly verifies path is a non-symlink regular file with mode 0600 (no group/other bits).
// Returns the raw os.ErrNotExist error when path is absent.
func VerifySecretFileReadOnly(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("file %s must not be a symlink", path)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("file %s must be a non-symlink regular file", path)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("file %s has insecure permissions %04o (expected 0600)", path, fi.Mode().Perm())
	}
	return nil
}

// CreateFileExclusive0600 creates targetPath exclusively with mode 0600, preserving os.ErrExist when present.
func CreateFileExclusive0600(targetPath string, content []byte) error {
	f, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = os.Remove(targetPath)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// OpenFileAppend0600 verifies targetPath is not a symlink or non-regular file and opens it for mode-0600 append.
func OpenFileAppend0600(targetPath string) (*os.File, error) {
	if fi, err := os.Lstat(targetPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("refusing non-regular file path %s", targetPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	_ = f.Chmod(0o600)
	return f, nil
}

// OpenLockFile0600 refuses a symlinked lock path and opens or creates it read-write with mode 0600.
func OpenLockFile0600(lockPath string) (*os.File, error) {
	if fi, err := os.Lstat(lockPath); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing symlinked lock file %s", lockPath)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file %s: %w", lockPath, err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("chmod lock file: %w", err)
	}
	return f, nil
}

// VerifyHomeReadOnly performs a strictly non-mutating lstat check across <TETHER_HOME> and known state paths.
func VerifyHomeReadOnly(home string) error {
	if !filepath.IsAbs(home) {
		return fmt.Errorf("tether home must be an absolute path: %q", home)
	}
	home = filepath.Clean(home)
	fi, err := os.Lstat(home)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat %s: %w", home, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("tether home %s must not be a symlink", home)
	}
	if !fi.IsDir() {
		return fmt.Errorf("tether home %s is not a directory", home)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("tether home %s has insecure permissions %04o (expected 0700)", home, fi.Mode().Perm())
	}

	knownDirs := []string{
		RunDir(home),
		LogsDir(home),
		RoomsLogDir(home),
		OAuthDir(home),
		StateDir(home),
	}
	for _, d := range knownDirs {
		dfi, err := os.Lstat(d)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat %s: %w", d, err)
		}
		if dfi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("state directory %s must not be a symlink", d)
		}
		if !dfi.IsDir() {
			return fmt.Errorf("state path %s must be a directory", d)
		}
		if dfi.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("state directory %s has insecure permissions %04o (expected 0700)", d, dfi.Mode().Perm())
		}
	}

	knownFiles := []string{
		ConfigPath(home),
		OAuthClientPath(home),
		OAuthPasswordPath(home),
		AuditLogPath(home),
		LockPath(home),
		PIDPath(home),
		SocketPath(home),
	}
	for _, f := range knownFiles {
		ffi, err := os.Lstat(f)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat %s: %w", f, err)
		}
		if ffi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("state file %s must not be a symlink", f)
		}
		if ffi.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("state file %s has insecure permissions %04o (expected 0600)", f, ffi.Mode().Perm())
		}
	}
	return nil
}

func ensureSecureDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", dir, err)
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("mkdir %s: %w", dir, err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("chmod %s: %w", dir, err)
		}
		fi, err = os.Lstat(dir)
		if err != nil {
			return fmt.Errorf("verify %s: %w", dir, err)
		}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("directory %s must not be a symlink", dir)
	}
	if !fi.IsDir() {
		return fmt.Errorf("path %s is not a directory", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("directory %s has insecure permissions %04o (expected 0700)", dir, fi.Mode().Perm())
	}
	return nil
}

// WriteFileAtomic0600 writes content atomically to a non-symlink regular file with mode 0600 inside dir.
func WriteFileAtomic0600(targetPath string, content []byte) error {
	if fi, err := os.Lstat(targetPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to overwrite symlink %s", targetPath)
		}
		if fi.IsDir() {
			return fmt.Errorf("refusing to overwrite directory %s", targetPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return fmt.Errorf("rename %s: %w", targetPath, err)
	}
	cleanup = false
	return nil
}

// WriteFileAtomicPerm writes content atomically to targetPath preserving the specified file mode.
func WriteFileAtomicPerm(targetPath string, content []byte, perm os.FileMode) error {
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".tether-edit-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ShortTempDir returns a short temporary directory base keeping macOS UDS paths within the 103-byte sun_path budget.
func ShortTempDir() string {
	return "/tmp"
}
