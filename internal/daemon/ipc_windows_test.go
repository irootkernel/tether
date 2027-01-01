//go:build windows

package daemon

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/windows"

	"tether/internal/config"
)

var _ = Describe("Windows Named Pipe IPC, owner-SID verification, and LockFileEx", func() {
	It("verifies Named Pipe owner SIDs against current user and SYSTEM only", func() {
		userSID, systemSID, err := currentUserAndSystemSIDs()
		Expect(err).NotTo(HaveOccurred())
		worldSID, err := windows.CreateWellKnownSid(windows.WinWorldSid)
		Expect(err).NotTo(HaveOccurred())
		usersSID, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
		Expect(err).NotTo(HaveOccurred())

		Expect(VerifyPipeOwnerSID(userSID, userSID, systemSID)).To(Succeed())
		Expect(VerifyPipeOwnerSID(systemSID, userSID, systemSID)).To(Succeed())
		Expect(VerifyPipeOwnerSID(worldSID, userSID, systemSID)).To(HaveOccurred())
		Expect(VerifyPipeOwnerSID(usersSID, userSID, systemSID)).To(HaveOccurred())
		Expect(VerifyPipeOwnerSID(nil, userSID, systemSID)).To(HaveOccurred())
	})

	It("wraps transient Accept errors as net.Error with Temporary() == true", func() {
		baseErr := errors.New("transient pipe glitch")
		var netErr net.Error = &temporaryPipeError{err: baseErr}
		Expect(netErr.Temporary()).To(BeTrue())
		Expect(netErr.Timeout()).To(BeFalse())
		Expect(netErr.Error()).To(Equal(baseErr.Error()))
		Expect(errors.Is(netErr, baseErr)).To(BeTrue())
	})

	It("serves HTTP over Named Pipe, enforces first-instance lock, and reports read-only probes", func() {
		home := filepath.Join(GinkgoT().TempDir(), "tether-pipe")
		Expect(config.EnsureHomeDirs(home, "run", "logs")).To(Succeed())

		Expect(controlPlaneExistsReadOnly(home)).To(BeFalse())

		ln, cleanup, err := listenControlPlane(home)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(cleanup)

		// Duplicate first-instance listener must fail closed.
		dupLn, dupCleanup, dupErr := listenControlPlane(home)
		if dupErr == nil {
			dupCleanup()
			_ = dupLn.Close()
		}
		Expect(dupErr).To(HaveOccurred())

		mux := BuildUDSMux(
			func() StatusInfo {
				return StatusInfo{
					ServiceState: "running",
					PID:          4242,
					Version:      "0.1.1",
					Home:         home,
					SocketPath:   config.SocketPath(home),
					ListenAddr:   "127.0.0.1:47502",
				}
			},
			nil,
			nil,
		)
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		serveDone := make(chan error, 1)
		go func() {
			serveDone <- srv.Serve(ln)
		}()

		Expect(controlPlaneExistsReadOnly(home)).To(BeTrue())
		Expect(ProbeControlPlaneRunningReadOnly(home)).To(BeTrue())

		client := NewControlPlaneHTTPClient(config.SocketPath(home), 2*time.Second)
		resp, err := client.Get("http://unix/v1/status")
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = resp.Body.Close() }()
		Expect(resp.StatusCode).To(Equal(http.StatusOK))

		var env struct {
			OK   bool       `json:"ok"`
			Data StatusInfo `json:"data"`
		}
		Expect(json.NewDecoder(resp.Body).Decode(&env)).To(Succeed())
		Expect(env.OK).To(BeTrue())
		Expect(env.Data.PID).To(Equal(4242))
		Expect(env.Data.SocketPath).To(Equal(config.SocketPath(home)))

		_ = srv.Close()
		cleanup()
		Eventually(serveDone, 3*time.Second).Should(Receive())

		deadPaths := deadControlPlanePaths(home)
		Expect(deadPaths).To(Equal([]string{config.PIDPath(home)}))
	})

	It("handles consecutive requests with DisableKeepAlives without zero-instance gaps", func() {
		home := filepath.Join(GinkgoT().TempDir(), "tether-pipe-seq")
		Expect(config.EnsureHomeDirs(home, "run", "logs")).To(Succeed())

		ln, cleanup, err := listenControlPlane(home)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(cleanup)

		mux := BuildUDSMux(
			func() StatusInfo {
				return StatusInfo{
					ServiceState: "running",
					PID:          4242,
					Version:      "0.1.1",
					Home:         home,
					SocketPath:   config.SocketPath(home),
					ListenAddr:   "127.0.0.1:47502",
				}
			},
			nil,
			nil,
		)
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		serveDone := make(chan error, 1)
		go func() {
			serveDone <- srv.Serve(ln)
		}()

		client := NewControlPlaneHTTPClient(config.SocketPath(home), 2*time.Second)
		tr, ok := client.Transport.(*http.Transport)
		Expect(ok).To(BeTrue())
		Expect(tr.DisableKeepAlives).To(BeTrue())

		for i := 0; i < 5; i++ {
			resp, err := client.Get("http://unix/v1/status")
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(http.StatusOK))

			var env struct {
				OK   bool       `json:"ok"`
				Data StatusInfo `json:"data"`
			}
			decErr := json.NewDecoder(resp.Body).Decode(&env)
			_ = resp.Body.Close()
			Expect(decErr).NotTo(HaveOccurred())
			Expect(env.OK).To(BeTrue())
			Expect(env.Data.PID).To(Equal(4242))
		}

		_ = srv.Close()
		cleanup()
		Eventually(serveDone, 3*time.Second).Should(Receive())
	})

	It("preserves unread >64 KB JSON response bodies on server pipe close with DisableKeepAlives", func() {
		home := filepath.Join(GinkgoT().TempDir(), "tether-pipe-large")
		Expect(config.EnsureHomeDirs(home, "run", "logs")).To(Succeed())

		ln, cleanup, err := listenControlPlane(home)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(cleanup)

		wantPayload := strings.Repeat("0123456789abcdef", 6*1024) // 96 KB
		mux := BuildUDSMux(
			func() StatusInfo { return StatusInfo{ServiceState: "running"} },
			nil,
			func(m *http.ServeMux) {
				m.HandleFunc("/v1/large", func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]string{"payload": wantPayload})
				})
			},
		)
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		serveDone := make(chan error, 1)
		go func() {
			serveDone <- srv.Serve(ln)
		}()

		client := NewControlPlaneHTTPClient(config.SocketPath(home), 5*time.Second)
		tr, ok := client.Transport.(*http.Transport)
		Expect(ok).To(BeTrue())
		Expect(tr.DisableKeepAlives).To(BeTrue())

		resp, err := client.Get("http://unix/v1/large")
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = resp.Body.Close() }()
		Expect(resp.StatusCode).To(Equal(http.StatusOK))

		var got struct {
			Payload string `json:"payload"`
		}
		Expect(json.NewDecoder(resp.Body).Decode(&got)).To(Succeed())
		Expect(got.Payload).To(Equal(wantPayload))

		_ = srv.Close()
		cleanup()
		Eventually(serveDone, 3*time.Second).Should(Receive())
	})

	It("enforces exclusive LockFileEx locking and read-only lock probing", func() {
		home := filepath.Join(GinkgoT().TempDir(), "tether-lock")
		Expect(config.EnsureHomeDirs(home, "run")).To(Succeed())

		held, err := IsLockHeldReadOnly(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(held).To(BeFalse())

		lockPath := config.LockPath(home)
		f1, err := config.OpenLockFile0600(lockPath)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = f1.Close() })

		Expect(AcquireLock(f1)).To(Succeed())

		held, err = IsLockHeldReadOnly(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(held).To(BeTrue())

		f2, err := config.OpenLockFile0600(lockPath)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = f2.Close() })

		Expect(errors.Is(AcquireLock(f2), ErrAlreadyRunning)).To(BeTrue())

		Expect(ReleaseLock(f1)).To(Succeed())

		held, err = IsLockHeldReadOnly(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(held).To(BeFalse())
	})
})
