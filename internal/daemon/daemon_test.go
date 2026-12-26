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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/daemon"
)

func TestDaemon(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal Daemon Suite")
}

func tempDaemonHome() string {
	base, err := os.MkdirTemp("/tmp", "tt-dm-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

var _ = Describe("Daemon environment hygiene, muxes, and clean retention", func() {
	It("scrubs Aquarium and Herdr variables from daemon environments", func() {
		in := []string{
			"PATH=/opt/homebrew/bin:/usr/bin",
			"AQUARIUM_CONTEXT=task-handler",
			"HERDR_PANE_ID=%42",
			"HERDR_TAB_ID=@2",
			"HERDR_WORKSPACE_ID=ws-1",
			"TETHER_HOME=/tmp/tt",
		}
		out := daemon.ScrubEnv(in)
		Expect(out).To(Equal([]string{
			"PATH=/opt/homebrew/bin:/usr/bin",
			"TETHER_HOME=/tmp/tt",
		}))
	})

	It("serves UDS control-plane and HTTP healthz muxes in-memory", func() {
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
		Expect(rec.Code).To(Equal(http.StatusOK))
		var env struct {
			OK   bool              `json:"ok"`
			Data daemon.StatusInfo `json:"data"`
		}
		Expect(json.Unmarshal(rec.Body.Bytes(), &env)).To(Succeed())
		Expect(env.OK).To(BeTrue())
		Expect(env.Data.PID).To(Equal(12345))

		recBad := httptest.NewRecorder()
		udsMux.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "http://unix/v1/shutdown", nil))
		Expect(recBad.Code).To(Equal(http.StatusMethodNotAllowed))

		recStop := httptest.NewRecorder()
		udsMux.ServeHTTP(recStop, httptest.NewRequest(http.MethodPost, "http://unix/v1/shutdown", nil))
		Expect(recStop.Code).To(Equal(http.StatusOK))
		Eventually(shutdownCalled).Should(Receive())

		httpMux := daemon.BuildHTTPMux("0.1.0", nil)
		recHealth := httptest.NewRecorder()
		httpMux.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		Expect(recHealth.Code).To(Equal(http.StatusOK))
	})

	It("preserves config, OAuth credentials, and active flock artifacts during clean", func() {
		home := tempDaemonHome()

		rep, err := daemon.Clean(home, daemon.CleanOptions{All: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(rep.Removed).To(BeEmpty())
		_, statErr := os.Lstat(home)
		Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())

		Expect(config.EnsureHomeDirs(home, "run", "logs", "logs/rooms", "oauth", "state")).To(Succeed())
		_, err = config.Init(home)
		Expect(err).NotTo(HaveOccurred())

		oauthFile := config.OAuthClientPath(home)
		stateFile := filepath.Join(config.StateDir(home), "keep.json")
		oldAudit := filepath.Join(config.LogsDir(home), "audit-2026-01-01.jsonl")
		recentAudit := config.AuditLogPath(home)
		roomLog := filepath.Join(config.RoomsLogDir(home), "arch-review.jsonl")
		deadPID := config.PIDPath(home)

		for _, f := range []string{oauthFile, stateFile, oldAudit, recentAudit, roomLog, deadPID} {
			Expect(os.WriteFile(f, []byte(`{"ok":true}`+"\n"), 0o600)).To(Succeed())
		}

		now := time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)
		thirtyDaysAgo := now.Add(-30 * 24 * time.Hour)
		oneDayAgo := now.Add(-24 * time.Hour)
		_ = os.Chtimes(oldAudit, thirtyDaysAgo, thirtyDaysAgo)
		_ = os.Chtimes(roomLog, thirtyDaysAgo, thirtyDaysAgo)
		_ = os.Chtimes(deadPID, thirtyDaysAgo, thirtyDaysAgo)
		_ = os.Chtimes(recentAudit, oneDayAgo, oneDayAgo)

		dur14d, err := daemon.ParseOlderThan("14d")
		Expect(err).NotTo(HaveOccurred())
		_, err = daemon.ParseOlderThan("0d")
		Expect(err).To(HaveOccurred())

		dryRep, err := daemon.Clean(home, daemon.CleanOptions{
			OlderThan: dur14d,
			DryRun:    true,
			Now:       now,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(dryRep.Removed).To(HaveLen(3))
		for _, p := range []string{oldAudit, roomLog, deadPID} {
			_, err := os.Lstat(p)
			Expect(err).NotTo(HaveOccurred())
		}

		realRep, err := daemon.Clean(home, daemon.CleanOptions{
			OlderThan: dur14d,
			DryRun:    false,
			Now:       now,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(realRep.Removed).To(HaveLen(3))
		_, err = os.Lstat(recentAudit)
		Expect(err).NotTo(HaveOccurred())

		Expect(os.WriteFile(deadPID, []byte(`{"pid":999}`+"\n"), 0o600)).To(Succeed())
		lockFile, err := os.OpenFile(config.LockPath(home), os.O_CREATE|os.O_RDWR, 0o600)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = lockFile.Close() })
		Expect(syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)).To(Succeed())

		lockedRep, err := daemon.Clean(home, daemon.CleanOptions{All: true, Now: now})
		Expect(err).NotTo(HaveOccurred())
		Expect(lockedRep.DaemonRunning).To(BeTrue())
		_, err = os.Lstat(deadPID)
		Expect(err).NotTo(HaveOccurred())
		_, err = os.Lstat(recentAudit)
		Expect(err).NotTo(HaveOccurred())

		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		allRep, err := daemon.Clean(home, daemon.CleanOptions{All: true, Now: now})
		Expect(err).NotTo(HaveOccurred())
		Expect(allRep.DaemonRunning).To(BeFalse())
		for _, preserved := range []string{config.ConfigPath(home), oauthFile, stateFile} {
			_, err := os.Lstat(preserved)
			Expect(err).NotTo(HaveOccurred())
		}
	})
})
