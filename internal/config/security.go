package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	// MaxSocketPathBytes is the maximum UTF-8 byte length for a macOS sun_path (104 bytes including NUL).
	MaxSocketPathBytes = 103
)

var (
	// ErrConfigAlreadyExists indicates `tether config init` found an existing config.yaml.
	ErrConfigAlreadyExists = errors.New("config.yaml already exists")
)

// ResolveHome determines <TETHER_HOME> from TETHER_HOME, ROOT_KERNEL_HOME, or ~/.root-kernel/tether.
func ResolveHome(getenv func(string) string, userHomeDir func() (string, error)) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}

	if raw := getenv("TETHER_HOME"); raw != "" {
		if !filepath.IsAbs(raw) {
			return "", fmt.Errorf("TETHER_HOME must be an absolute path: %q", raw)
		}
		return filepath.Clean(raw), nil
	}
	if raw := getenv("ROOT_KERNEL_HOME"); raw != "" {
		if !filepath.IsAbs(raw) {
			return "", fmt.Errorf("ROOT_KERNEL_HOME must be an absolute path: %q", raw)
		}
		return filepath.Join(filepath.Clean(raw), "tether"), nil
	}
	home, err := userHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot resolve user home directory: %w", err)
	}
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("resolved user home directory is not absolute: %q", home)
	}
	return filepath.Join(filepath.Clean(home), ".root-kernel", "tether"), nil
}

func ConfigPath(home string) string        { return filepath.Join(home, "config.yaml") }
func RunDir(home string) string            { return filepath.Join(home, "run") }
func SocketPath(home string) string        { return filepath.Join(home, "run", "tether.sock") }
func LockPath(home string) string          { return filepath.Join(home, "run", "tether.lock") }
func PIDPath(home string) string           { return filepath.Join(home, "run", "tether.pid") }
func OAuthDir(home string) string          { return filepath.Join(home, "oauth") }
func OAuthClientPath(home string) string   { return filepath.Join(home, "oauth", "client.json") }
func OAuthPasswordPath(home string) string { return filepath.Join(home, "oauth", "password.json") }
func LogsDir(home string) string           { return filepath.Join(home, "logs") }
func AuditLogPath(home string) string      { return filepath.Join(home, "logs", "audit.jsonl") }
func RoomsLogDir(home string) string       { return filepath.Join(home, "logs", "rooms") }
func StateDir(home string) string          { return filepath.Join(home, "state") }
func HerdrLedgerPath(home string) string   { return filepath.Join(home, "state", "herdr-owned.json") }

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
		HerdrLedgerPath(home),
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

// EnsureHomeDirs creates <TETHER_HOME> (mode 0700) and optional relative subdirectories safely for mutating commands.
func EnsureHomeDirs(home string, relSubdirs ...string) error {
	if _, _, err := ValidateSocketBudget(home); err != nil {
		return err
	}
	home = filepath.Clean(home)
	if err := ensureSecureDir(home); err != nil {
		return err
	}
	for _, sub := range relSubdirs {
		target := filepath.Join(home, sub)
		if err := ensureSecureDir(target); err != nil {
			return err
		}
	}
	return VerifyHomeReadOnly(home)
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
