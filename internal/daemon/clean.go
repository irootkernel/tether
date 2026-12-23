package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tether/internal/config"
)

// CleanOptions parameterizes global-scope `tether clean`.
type CleanOptions struct {
	All       bool
	OlderThan time.Duration
	DryRun    bool
	Now       time.Time
}

// CleanReport summarizes a global-scope `tether clean` execution.
type CleanReport struct {
	Scope         string   `json:"scope"`
	Mode          string   `json:"mode"`
	DryRun        bool     `json:"dry_run"`
	DaemonRunning bool     `json:"daemon_running"`
	Removed       []string `json:"removed"`
	RemovedBytes  int64    `json:"removed_bytes"`
	Preserved     []string `json:"preserved"`
}

// ParseOlderThan parses `<N>d` (N >= 1) or a positive Go duration string (`24h`, `30m`).
func ParseOlderThan(raw string) (time.Duration, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, errors.New("--older-than requires a non-empty duration such as 14d")
	}
	if strings.HasSuffix(trimmed, "d") {
		numStr := strings.TrimSuffix(trimmed, "d")
		days, err := strconv.Atoi(numStr)
		if err != nil || days < 1 {
			return 0, fmt.Errorf("invalid --older-than day duration %q (expected positive <Nd>, e.g. 14d)", raw)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	dur, err := time.ParseDuration(trimmed)
	if err != nil || dur <= 0 {
		return 0, fmt.Errorf("invalid --older-than duration %q (expected positive <Nd>, e.g. 14d)", raw)
	}
	return dur, nil
}

// IsLockHeldReadOnly checks whether <TETHER_HOME>/run/tether.lock is held by an active daemon without creating or mutating files.
func IsLockHeldReadOnly(home string) (bool, error) {
	lockPath := config.LockPath(home)
	fi, err := os.Lstat(lockPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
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

// Clean prunes stale logs and unheld dead UDS/PID remnants under <TETHER_HOME> while preserving config.yaml and oauth/.
func Clean(home string, opts CleanOptions) (CleanReport, error) {
	if opts.All == (opts.OlderThan > 0) {
		return CleanReport{}, errors.New("specify exactly one of --all or --older-than <Nd>")
	}
	if _, _, err := config.ValidateSocketBudget(home); err != nil {
		return CleanReport{}, err
	}
	if err := config.VerifyHomeReadOnly(home); err != nil {
		return CleanReport{}, err
	}

	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	mode := "all"
	if !opts.All {
		mode = "older_than"
	}

	rep := CleanReport{
		Scope:     "global",
		Mode:      mode,
		DryRun:    opts.DryRun,
		Removed:   []string{},
		Preserved: []string{"config.yaml", "oauth/"},
	}

	if _, err := os.Lstat(home); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return rep, nil
		}
		return CleanReport{}, err
	}

	lockHeld, err := IsLockHeldReadOnly(home)
	if err != nil {
		return CleanReport{}, err
	}
	rep.DaemonRunning = lockHeld

	cutoff := now.Add(-opts.OlderThan)
	type candidate struct {
		path string
		size int64
	}
	var candidates []candidate

	// 1. Dead runtime remnants in <TETHER_HOME>/run when daemon lock is NOT held.
	if !lockHeld {
		for _, deadPath := range []string{config.SocketPath(home), config.PIDPath(home)} {
			fi, err := os.Lstat(deadPath)
			if err != nil {
				continue
			}
			if fi.Mode()&os.ModeSymlink != 0 || fi.IsDir() {
				continue
			}
			if !opts.All && !fi.ModTime().Before(cutoff) {
				continue
			}
			candidates = append(candidates, candidate{path: deadPath, size: fi.Size()})
		}
	}

	// 2. Log files under <TETHER_HOME>/logs and <TETHER_HOME>/logs/rooms (never config.yaml, oauth/, or state/).
	collectLogs := func(dir string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			full := filepath.Join(dir, name)
			fi, err := os.Lstat(full)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				return err
			}
			if fi.Mode()&os.ModeSymlink != 0 || fi.IsDir() || !fi.Mode().IsRegular() {
				continue
			}
			if !strings.HasSuffix(name, ".jsonl") && !strings.HasSuffix(name, ".log") {
				continue
			}
			if lockHeld && (full == config.AuditLogPath(home) || name == "daemon.log") {
				continue
			}
			if !opts.All && !fi.ModTime().Before(cutoff) {
				continue
			}
			candidates = append(candidates, candidate{path: full, size: fi.Size()})
		}
		return nil
	}

	if err := collectLogs(config.LogsDir(home)); err != nil {
		return CleanReport{}, err
	}
	if err := collectLogs(config.RoomsLogDir(home)); err != nil {
		return CleanReport{}, err
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].path < candidates[j].path
	})

	for _, c := range candidates {
		if !opts.DryRun {
			if err := os.Remove(c.path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return CleanReport{}, fmt.Errorf("remove %s: %w", c.path, err)
			}
		}
		rep.Removed = append(rep.Removed, c.path)
		rep.RemovedBytes += c.size
	}
	return rep, nil
}
