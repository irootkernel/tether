package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/tide"
)

var (
	// ErrAlreadyRunning indicates another tether daemon holds <TETHER_HOME>/run/tether.lock.
	ErrAlreadyRunning = errors.New("tether daemon is already running")
)

// StatusInfo reports daemon lifecycle state across `tether daemon status` and UDS `/v1/status`.
type StatusInfo struct {
	ServiceState string `json:"service_state"`
	PID          int    `json:"pid"`
	Version      string `json:"version"`
	Home         string `json:"home"`
	SocketPath   string `json:"socket_path"`
	ListenAddr   string `json:"listen_addr"`
	StartedAt    string `json:"started_at,omitempty"`
}

// AutoStartResult holds platform-neutral auto-start installation and removal metadata.
type AutoStartResult struct {
	Label     string
	Path      string
	ErrorCode string
	Removed   bool
	Status    StatusInfo
}

// Hooks allows higher-level subsystems (OAuth, MCP, Room) to mount routes on the UDS and loopback HTTP muxes.
type Hooks struct {
	RegisterUDS  func(mux *http.ServeMux)
	RegisterHTTP func(mux *http.ServeMux)
	OnReady      func(status StatusInfo)
}

// BuildUDSMux constructs the local UDS control-plane HTTP mux (`GET /v1/status`, `POST /v1/shutdown`, plus hooks).
func BuildUDSMux(statusFn func() StatusInfo, requestShutdown func(), registerExtra func(mux *http.ServeMux)) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = tide.WriteEnvelopeError(w, "METHOD_NOT_ALLOWED", "use GET /v1/status", false)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = tide.WriteEnvelopeOK(w, statusFn())
	})
	mux.HandleFunc("/v1/shutdown", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = tide.WriteEnvelopeError(w, "METHOD_NOT_ALLOWED", "use POST /v1/shutdown", false)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = tide.WriteEnvelopeOK(w, map[string]any{"shutting_down": true})
		if requestShutdown != nil {
			go requestShutdown()
		}
	})
	if registerExtra != nil {
		registerExtra(mux)
	}
	return mux
}

// BuildHTTPMux constructs the loopback HTTP mux (`GET /healthz` plus OAuth/MCP hooks).
func BuildHTTPMux(version string, registerExtra func(mux *http.ServeMux)) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = tide.WriteJSON(w, map[string]any{
			"ok":      true,
			"service": "tether",
			"version": version,
		})
	})
	if registerExtra != nil {
		registerExtra(mux)
	}
	return mux
}

// Run supervises the foreground tether daemon (`tether daemon run`), holding run/tether.lock and draining cleanly on SIGINT/SIGTERM.
func Run(ctx context.Context, home, version, listenOverride string, hooks Hooks) error {
	ApplyProcessEnvHygiene()

	if err := config.EnsureHomeDirs(home, "run", "logs"); err != nil {
		return err
	}
	cfg, _, err := config.Show(home)
	if err != nil {
		return err
	}
	if listenOverride != "" {
		if err := config.ValidateLoopbackAddr(listenOverride); err != nil {
			return err
		}
		cfg.ListenAddr = listenOverride
	}

	lockPath := config.LockPath(home)
	lockFile, err := config.OpenLockFile0600(lockPath)
	if err != nil {
		return err
	}
	defer func() { _ = lockFile.Close() }()
	if err := AcquireLock(lockFile); err != nil {
		return err
	}
	defer func() { _ = ReleaseLock(lockFile) }()

	sockPath := config.SocketPath(home)
	udsLn, cleanupControlPlane, err := listenControlPlane(home)
	if err != nil {
		return err
	}
	defer cleanupControlPlane()

	if err := config.ValidateLoopbackAddr(cfg.ListenAddr); err != nil {
		return err
	}
	tcpLn, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen tcp %s: %w", cfg.ListenAddr, err)
	}
	defer func() { _ = tcpLn.Close() }()

	actualListenAddr := tcpLn.Addr().String()
	startedAt := time.Now().UTC().Format(time.RFC3339)
	statusSnap := StatusInfo{
		ServiceState: "running",
		PID:          os.Getpid(),
		Version:      version,
		Home:         home,
		SocketPath:   sockPath,
		ListenAddr:   actualListenAddr,
		StartedAt:    startedAt,
	}

	pidBytes, err := json.Marshal(statusSnap)
	if err != nil {
		return err
	}
	pidPath := config.PIDPath(home)
	if err := config.WriteFileAtomic0600(pidPath, append(pidBytes, '\n')); err != nil {
		return fmt.Errorf("write pid file: %w", err)
	}
	defer func() { _ = os.Remove(pidPath) }()

	if os.Getenv("TETHER_PREVENT_SLEEP") == "1" {
		defer acquireSleepPrevention()()
	}

	runCtx, stopSignals := signal.NotifyContext(ctx, shutdownSignals()...)
	defer stopSignals()

	shutdownCtx, requestShutdown := context.WithCancel(runCtx)
	defer requestShutdown()

	udsServer := &http.Server{
		Handler:           BuildUDSMux(func() StatusInfo { return statusSnap }, requestShutdown, hooks.RegisterUDS),
		ReadHeaderTimeout: 10 * time.Second,
	}
	httpServer := &http.Server{
		Handler:           BuildHTTPMux(version, hooks.RegisterHTTP),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 2)
	go func() {
		if err := udsServer.Serve(udsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("uds server: %w", err)
		}
	}()
	go func() {
		if err := httpServer.Serve(tcpLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	if hooks.OnReady != nil {
		hooks.OnReady(statusSnap)
	}

	var serveErr error
	select {
	case <-shutdownCtx.Done():
	case serveErr = <-errCh:
		requestShutdown()
	}

	drainCtx, cancelDrain := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelDrain()
	_ = httpServer.Shutdown(drainCtx)
	_ = udsServer.Shutdown(drainCtx)
	return serveErr
}

// NewUDSHTTPClient builds an HTTP client bound strictly to <TETHER_HOME>/run/tether.sock.
func NewUDSHTTPClient(sockPath string, timeout time.Duration) *http.Client {
	return NewControlPlaneHTTPClient(sockPath, timeout)
}

// ProbeStatus queries daemon state read-only without creating directories or mutating files.
func ProbeStatus(home, version string) (StatusInfo, error) {
	sockPath, _, err := config.ValidateSocketBudget(home)
	if err != nil {
		return StatusInfo{}, err
	}
	cfg, _, err := config.Show(home)
	if err != nil {
		return StatusInfo{}, err
	}
	stopped := StatusInfo{
		ServiceState: "stopped",
		PID:          0,
		Version:      version,
		Home:         home,
		SocketPath:   sockPath,
		ListenAddr:   cfg.ListenAddr,
	}

	if !controlPlaneExistsReadOnly(home) {
		return stopped, nil
	}

	client := NewControlPlaneHTTPClient(sockPath, 500*time.Millisecond)
	resp, err := client.Get("http://unix/v1/status")
	if err != nil {
		return stopped, nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return stopped, nil
	}

	var env struct {
		OK   bool       `json:"ok"`
		Data StatusInfo `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil || !env.OK {
		return stopped, nil
	}
	if env.Data.ServiceState == "" {
		env.Data.ServiceState = "running"
	}
	return env.Data, nil
}

// StartBackground launches `tether daemon run` in the background idempotently and waits until its UDS socket is ready.
func StartBackground(home, version, exePath, listenOverride string) (StatusInfo, bool, error) {
	st, err := ProbeStatus(home, version)
	if err != nil {
		return StatusInfo{}, false, err
	}
	if st.ServiceState == "running" {
		return st, true, nil
	}
	if listenOverride != "" {
		if err := config.ValidateLoopbackAddr(listenOverride); err != nil {
			return StatusInfo{}, false, err
		}
	}
	if err := config.EnsureHomeDirs(home, "run", "logs"); err != nil {
		return StatusInfo{}, false, err
	}

	if exePath == "" {
		exePath, err = os.Executable()
		if err != nil {
			return StatusInfo{}, false, fmt.Errorf("resolve executable: %w", err)
		}
	}

	logPath := filepath.Join(config.LogsDir(home), "daemon.log")
	logFile, err := config.OpenFileAppend0600(logPath)
	if err != nil {
		return StatusInfo{}, false, fmt.Errorf("open daemon log %s: %w", logPath, err)
	}

	argv := []string{"daemon", "run"}
	if listenOverride != "" {
		argv = append(argv, "--listen-addr", listenOverride)
	}
	cmd := exec.Command(exePath, argv...)
	cmd.Env = append(ScrubEnv(os.Environ()), "TETHER_HOME="+home)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	configureDetachedCmd(cmd)

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return StatusInfo{}, false, fmt.Errorf("spawn daemon: %w", err)
	}
	_ = logFile.Close()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case exitErr := <-waitCh:
			logTail, _ := os.ReadFile(logPath)
			msg := strings.TrimSpace(string(bytes.TrimSpace(logTail)))
			if msg != "" {
				return StatusInfo{}, false, fmt.Errorf("daemon exited early (%v): %s", exitErr, msg)
			}
			return StatusInfo{}, false, fmt.Errorf("daemon exited early: %w", exitErr)
		default:
		}
		cur, err := ProbeStatus(home, version)
		if err == nil && cur.ServiceState == "running" {
			return cur, false, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return StatusInfo{}, false, errors.New("timed out waiting for tether daemon UDS readiness")
}

// StopBackground stops a running background tether daemon idempotently without touching herdr, hc, or tailscale.
func StopBackground(home, version string) (StatusInfo, bool, error) {
	st, err := ProbeStatus(home, version)
	if err != nil {
		return StatusInfo{}, false, err
	}
	lockHeld, err := IsLockHeldReadOnly(home)
	if err != nil {
		return StatusInfo{}, false, err
	}

	if st.ServiceState == "stopped" && !lockHeld {
		cleanupDeadControlPlaneRemnants(home)
		return st, true, nil
	}

	sockPath := config.SocketPath(home)
	client := NewControlPlaneHTTPClient(sockPath, 1*time.Second)
	req, _ := http.NewRequest(http.MethodPost, "http://unix/v1/shutdown", nil)
	resp, postErr := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}

	if postErr != nil || (resp != nil && resp.StatusCode != http.StatusOK) {
		if pid := readRecordedPID(home); pid > 1 {
			terminateDaemonPIDFallback(pid)
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		held, _ := IsLockHeldReadOnly(home)
		cur, probeErr := ProbeStatus(home, version)
		if !held && probeErr == nil && cur.ServiceState == "stopped" {
			cleanupDeadControlPlaneRemnants(home)
			return cur, false, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return StatusInfo{}, false, errors.New("timed out waiting for tether daemon to drain and stop")
}

func readRecordedPID(home string) int {
	raw, err := os.ReadFile(config.PIDPath(home))
	if err != nil {
		return 0
	}
	var st StatusInfo
	if err := json.Unmarshal(raw, &st); err != nil {
		return 0
	}
	return st.PID
}
