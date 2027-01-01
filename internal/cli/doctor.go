package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/herdr"
	"tether/internal/tide"
)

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
		if runtime.GOOS == "windows" {
			remediation = append(remediation, "Configure an absolute TETHER_HOME directory path.")
		} else {
			remediation = append(remediation, "Configure an absolute TETHER_HOME path with <= 103-byte run/tether.sock length.")
		}
		return tide.NewDoctorReport(Version, "blocked", "stopped", checks, remediation)
	}

	// 1. Socket path byte budget (<= 103 bytes on macOS).
	budgetOK, budgetSummary, budgetRem := config.SocketBudgetDoctorSummary(home)
	if !budgetOK {
		failed = true
		checks = append(checks, tide.DoctorCheck{
			ID:      "uds.socket_path_budget",
			Status:  "fail",
			Summary: budgetSummary,
		})
		if budgetRem != "" {
			remediation = append(remediation, budgetRem)
		}
	} else {
		checks = append(checks, tide.DoctorCheck{
			ID:      "uds.socket_path_budget",
			Status:  "pass",
			Summary: budgetSummary,
		})
	}

	// 2. State permissions and read-only config validation.
	permErr := config.VerifyHomeReadOnly(home)
	if permErr == nil && budgetOK {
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
		remediation = append(remediation, config.StatePermissionsDoctorRemediation(home))
	} else {
		_, statErr := os.Lstat(home)
		checks = append(checks, tide.DoctorCheck{
			ID:      "state.permissions",
			Status:  "pass",
			Summary: config.StatePermissionsDoctorSummary(statErr == nil),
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
	if !failed && daemon.ProbeControlPlaneRunningReadOnly(home) {
		serviceState = "running"
	}

	status := "ready"
	if failed {
		status = "blocked"
	}
	return tide.NewDoctorReport(Version, status, serviceState, checks, remediation)
}
