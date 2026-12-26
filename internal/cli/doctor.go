package cli

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/herdr"
	"tether/internal/tide"
)

// probeDaemonRunningReadOnly checks whether a live tether daemon responds on <TETHER_HOME>/run/tether.sock without mutating files.
func probeDaemonRunningReadOnly(home string) bool {
	sockPath := config.SocketPath(home)
	fi, err := os.Lstat(sockPath)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 || fi.Mode()&os.ModeSocket == 0 {
		return false
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return false
	}

	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sockPath)
		},
		DisableKeepAlives: true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   500 * time.Millisecond,
	}
	req, err := http.NewRequest(http.MethodGet, "http://unix/v1/status", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func evaluateDoctor(home string, homeErr error, getenv func(string) string) tide.DoctorReport {
	var checks []tide.DoctorCheck
	var remediation []string
	failed := false

	if homeErr != nil {
		checks = append(checks, tide.DoctorCheck{
			ID:      "uds.socket_path_budget",
			Status:  "fail",
			Summary: homeErr.Error(),
		})
		remediation = append(remediation, "Configure an absolute TETHER_HOME path with <= 103-byte run/tether.sock length.")
		return tide.NewDoctorReport(Version, "blocked", "stopped", checks, remediation)
	}

	// 1. Socket path byte budget (<= 103 bytes on macOS).
	_, sockBytes, budgetErr := config.ValidateSocketBudget(home)
	if budgetErr != nil {
		failed = true
		checks = append(checks, tide.DoctorCheck{
			ID:      "uds.socket_path_budget",
			Status:  "fail",
			Summary: budgetErr.Error(),
		})
		remediation = append(remediation, "Set TETHER_HOME to a shorter directory so <TETHER_HOME>/run/tether.sock is <= 103 bytes.")
	} else {
		checks = append(checks, tide.DoctorCheck{
			ID:      "uds.socket_path_budget",
			Status:  "pass",
			Summary: fmt.Sprintf("resolved socket path is %d bytes (<= %d-byte macOS sun_path limit)", sockBytes, config.MaxSocketPathBytes),
		})
	}

	// 2. State permissions and read-only config validation.
	permErr := config.VerifyHomeReadOnly(home)
	if permErr == nil && budgetErr == nil {
		_, _, cfgErr := config.Show(home)
		permErr = cfgErr
	}
	if permErr != nil {
		failed = true
		checks = append(checks, tide.DoctorCheck{
			ID:      "state.permissions",
			Status:  "fail",
			Summary: permErr.Error(),
		})
		remediation = append(remediation, fmt.Sprintf("Repair %s permissions (0700 dirs, 0600 files, no symlinks) and validate config.yaml.", home))
	} else {
		summary := "state root absent or mode 0700 (read-only probe)"
		if _, err := os.Lstat(home); err == nil {
			summary = "state root and configuration verified (0700/0600, read-only probe)"
		}
		checks = append(checks, tide.DoctorCheck{
			ID:      "state.permissions",
			Status:  "pass",
			Summary: summary,
		})
	}

	// 3. Optional external runtime binaries (read-only PATH probe; never block stopped readiness).
	if getenv == nil {
		getenv = os.Getenv
	}
	var detected []string
	for _, spec := range []struct {
		label  string
		envKey string
		bin    string
	}{
		{"hc", "TETHER_HC_BIN", "hc"},
		{"herdr-app", "TETHER_HERDR_APP_BIN", "herdr-app"},
		{"tailscale", "", "tailscale"},
	} {
		candidate := spec.bin
		if spec.envKey != "" {
			if override := strings.TrimSpace(getenv(spec.envKey)); override != "" {
				candidate = override
			}
		}
		if _, err := exec.LookPath(candidate); err == nil {
			detected = append(detected, spec.label)
		}
	}
	optSummary := "hc, herdr-app, and tailscale optional when stopped (or compatible when present)"
	if len(detected) > 0 {
		optSummary = fmt.Sprintf("hc, herdr-app, and tailscale optional when stopped (detected: %s)", strings.Join(detected, ", "))
	}
	checks = append(checks, tide.DoctorCheck{
		ID:      "runtime.optional_binaries",
		Status:  "pass",
		Summary: optSummary,
	})

	// 4. Non-starting, non-blocking read-only herdr-core AF_UNIX readiness check.
	coreProbe := herdr.ProbeCoreReadiness(context.Background(), "", getenv)
	coreSummary := "herdr-core not running / unavailable (optional when stopped)"
	if coreProbe.Reachable {
		if coreProbe.Version != "" {
			coreSummary = fmt.Sprintf("herdr-core reachable (version %s, socket %s)", coreProbe.Version, coreProbe.SocketPath)
		} else {
			coreSummary = fmt.Sprintf("herdr-core reachable (socket %s)", coreProbe.SocketPath)
		}
	}
	checks = append(checks, tide.DoctorCheck{
		ID:      "herdr_core.readiness",
		Status:  "pass",
		Summary: coreSummary,
	})

	serviceState := "stopped"
	if !failed && probeDaemonRunningReadOnly(home) {
		serviceState = "running"
	}

	status := "ready"
	if failed {
		status = "blocked"
	}
	return tide.NewDoctorReport(Version, status, serviceState, checks, remediation)
}
