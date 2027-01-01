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
func LockPath(home string) string          { return filepath.Join(home, "run", "tether.lock") }
func PIDPath(home string) string           { return filepath.Join(home, "run", "tether.pid") }
func OAuthDir(home string) string          { return filepath.Join(home, "oauth") }
func OAuthClientPath(home string) string   { return filepath.Join(home, "oauth", "client.json") }
func OAuthPasswordPath(home string) string { return filepath.Join(home, "oauth", "password.json") }
func LogsDir(home string) string           { return filepath.Join(home, "logs") }
func DaemonLogPath(home string) string     { return filepath.Join(home, "logs", "daemon.log") }
func AuditLogPath(home string) string      { return filepath.Join(home, "logs", "audit.jsonl") }
func RoomsLogDir(home string) string       { return filepath.Join(home, "logs", "rooms") }
func StateDir(home string) string          { return filepath.Join(home, "state") }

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
