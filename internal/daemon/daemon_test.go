package daemon_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"tether/internal/config"
	"tether/internal/daemon"
)

func tempDaemonHome(t *testing.T) string {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "tt-dm-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

func TestScrubEnvStripsAquariumAndHerdrVars(t *testing.T) {
	t.Parallel()

	in := []string{
		"PATH=/opt/homebrew/bin:/usr/bin",
		"AQUARIUM_CONTEXT=task-handler",
		"HERDR_PANE_ID=%42",
		"HERDR_TAB_ID=@2",
		"HERDR_WORKSPACE_ID=ws-1",
		"TETHER_HOME=/tmp/tt",
	}
	out := daemon.ScrubEnv(in)
	if len(out) != 2 || out[0] != "PATH=/opt/homebrew/bin:/usr/bin" || out[1] != "TETHER_HOME=/tmp/tt" {
		t.Fatalf("unexpected scrubbed env: %#v", out)
	}
}

func TestInMemoryUDSAndHTTPMuxes(t *testing.T) {
	t.Parallel()

	shutdownCalled := make(chan struct{}, 1)
	udsMux := daemon.BuildUDSMux(
		func() daemon.StatusInfo {
			return daemon.StatusInfo{
				ServiceState: "running",
				PID:          12345,
				Version:      "0.1.0",
				Home:         "/tmp/tt",
				SocketPath:   "/tmp/tt/run/tether.sock",
				ListenAddr:   "127.0.0.1:47502",
			}
		},
		func() {
			select {
			case shutdownCalled <- struct{}{}:
			default:
			}
		},
		nil,
	)

	req := httptest.NewRequest(http.MethodGet, "http://unix/v1/status", nil)
	rec := httptest.NewRecorder()
	udsMux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/status expected 200, got %d", rec.Code)
	}
	var env struct {
		OK   bool              `json:"ok"`
		Data daemon.StatusInfo `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || !env.OK || env.Data.PID != 12345 {
		t.Fatalf("unexpected status response: %s (err=%v)", rec.Body.String(), err)
	}

	// Wrong method rejected with 405.
	recBad := httptest.NewRecorder()
	udsMux.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "http://unix/v1/shutdown", nil))
	if recBad.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /v1/shutdown expected 405, got %d", recBad.Code)
	}

	recStop := httptest.NewRecorder()
	udsMux.ServeHTTP(recStop, httptest.NewRequest(http.MethodPost, "http://unix/v1/shutdown", nil))
	if recStop.Code != http.StatusOK {
		t.Fatalf("POST /v1/shutdown expected 200, got %d", recStop.Code)
	}
	select {
	case <-shutdownCalled:
	case <-time.After(time.Second):
		t.Fatalf("expected shutdown callback invocation")
	}

	httpMux := daemon.BuildHTTPMux("0.1.0", nil)
	recHealth := httptest.NewRecorder()
	httpMux.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recHealth.Code != http.StatusOK {
		t.Fatalf("GET /healthz expected 200, got %d", recHealth.Code)
	}
}

func TestCleanPreservesConfigAndOAuthAndRespectsDryRunAndLocks(t *testing.T) {
	t.Parallel()

	home := tempDaemonHome(t)

	// Clean on absent home performs zero filesystem writes.
	rep, err := daemon.Clean(home, daemon.CleanOptions{All: true})
	if err != nil || len(rep.Removed) != 0 {
		t.Fatalf("Clean on absent home failed: rep=%#v err=%v", rep, err)
	}
	if _, statErr := os.Lstat(home); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Clean on absent home must not create directory")
	}

	// Populate config.yaml, oauth/client.json, state/herdr-owned.json, logs, and dead PID/socket remnants.
	if err := config.EnsureHomeDirs(home, "run", "logs", "logs/rooms", "oauth", "state"); err != nil {
		t.Fatalf("EnsureHomeDirs: %v", err)
	}
	if _, err := config.Init(home); err != nil {
		t.Fatalf("config.Init: %v", err)
	}
	oauthFile := config.OAuthClientPath(home)
	ledgerFile := config.HerdrLedgerPath(home)
	oldAudit := filepath.Join(config.LogsDir(home), "audit-2026-01-01.jsonl")
	recentAudit := config.AuditLogPath(home)
	roomLog := filepath.Join(config.RoomsLogDir(home), "arch-review.jsonl")
	deadPID := config.PIDPath(home)

	for _, f := range []string{oauthFile, ledgerFile, oldAudit, recentAudit, roomLog, deadPID} {
		if err := os.WriteFile(f, []byte(`{"ok":true}`+"\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}

	now := time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)
	thirtyDaysAgo := now.Add(-30 * 24 * time.Hour)
	oneDayAgo := now.Add(-24 * time.Hour)
	_ = os.Chtimes(oldAudit, thirtyDaysAgo, thirtyDaysAgo)
	_ = os.Chtimes(roomLog, thirtyDaysAgo, thirtyDaysAgo)
	_ = os.Chtimes(deadPID, thirtyDaysAgo, thirtyDaysAgo)
	_ = os.Chtimes(recentAudit, oneDayAgo, oneDayAgo)

	dur14d, err := daemon.ParseOlderThan("14d")
	if err != nil {
		t.Fatalf("ParseOlderThan(14d): %v", err)
	}
	if _, err := daemon.ParseOlderThan("0d"); err == nil {
		t.Fatalf("expected 0d to be rejected")
	}

	// Dry-run removes nothing on disk.
	dryRep, err := daemon.Clean(home, daemon.CleanOptions{
		OlderThan: dur14d,
		DryRun:    true,
		Now:       now,
	})
	if err != nil || len(dryRep.Removed) != 3 {
		t.Fatalf("expected 3 dry-run candidates, got %#v (err=%v)", dryRep, err)
	}
	for _, p := range []string{oldAudit, roomLog, deadPID} {
		if _, err := os.Lstat(p); err != nil {
			t.Fatalf("dry-run deleted %s unexpectedly: %v", p, err)
		}
	}

	// Real --older-than 14d removes the 3 stale artifacts while keeping recentAudit, config.yaml, oauth/, and state/.
	realRep, err := daemon.Clean(home, daemon.CleanOptions{
		OlderThan: dur14d,
		DryRun:    false,
		Now:       now,
	})
	if err != nil || len(realRep.Removed) != 3 {
		t.Fatalf("expected 3 removed files, got %#v (err=%v)", realRep, err)
	}
	if _, err := os.Lstat(recentAudit); err != nil {
		t.Fatalf("recent audit log should be preserved under 14d cutoff: %v", err)
	}

	// Hold flock on run/tether.lock and verify Clean --all preserves active audit.jsonl and run/tether.pid.
	if err := os.WriteFile(deadPID, []byte(`{"pid":999}`+"\n"), 0o600); err != nil {
		t.Fatalf("rewrite pid: %v", err)
	}
	lockFile, err := os.OpenFile(config.LockPath(home), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatalf("open lock: %v", err)
	}
	defer func() { _ = lockFile.Close() }()
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("flock: %v", err)
	}

	lockedRep, err := daemon.Clean(home, daemon.CleanOptions{All: true, Now: now})
	if err != nil || !lockedRep.DaemonRunning {
		t.Fatalf("expected DaemonRunning=true under flock, got %#v (err=%v)", lockedRep, err)
	}
	if _, err := os.Lstat(deadPID); err != nil {
		t.Fatalf("active pid file must not be removed while lock is held: %v", err)
	}
	if _, err := os.Lstat(recentAudit); err != nil {
		t.Fatalf("active audit.jsonl must not be removed while lock is held: %v", err)
	}

	// Release lock and run Clean --all: removes remaining logs & dead pid while preserving config.yaml, oauth/, and state/.
	_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
	allRep, err := daemon.Clean(home, daemon.CleanOptions{All: true, Now: now})
	if err != nil || allRep.DaemonRunning {
		t.Fatalf("Clean --all unlocked failed: %#v (err=%v)", allRep, err)
	}
	for _, preserved := range []string{config.ConfigPath(home), oauthFile, ledgerFile} {
		if _, err := os.Lstat(preserved); err != nil {
			t.Fatalf("Clean --all must preserve %s: %v", preserved, err)
		}
	}
}
