//go:build darwin

package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// LaunchAgentLabel is the canonical macOS user LaunchAgent identifier for tether.
	LaunchAgentLabel = "xyz.rootkernel.tether"
	// LaunchAgentPlistFilename is the plist filename inside ~/Library/LaunchAgents.
	LaunchAgentPlistFilename = LaunchAgentLabel + ".plist"
)

func launchctlBin(getenv func(string) string) string {
	if getenv != nil {
		if b := strings.TrimSpace(getenv("TETHER_LAUNCHCTL_BIN")); b != "" {
			return b
		}
	}
	return "launchctl"
}

func launchctlGUIDomain() string {
	return fmt.Sprintf("gui/%d", os.Geteuid())
}

func launchctlServiceTarget() string {
	return fmt.Sprintf("gui/%d/%s", os.Geteuid(), LaunchAgentLabel)
}

// ResolveLaunchAgentPlistPath resolves ~/Library/LaunchAgents/xyz.rootkernel.tether.plist (honoring TETHER_LAUNCHAGENTS_DIR for test isolation).
func ResolveLaunchAgentPlistPath(getenv func(string) string, userHomeDir func() (string, error)) (string, error) {
	if getenv != nil {
		if dir := strings.TrimSpace(getenv("TETHER_LAUNCHAGENTS_DIR")); dir != "" {
			if !filepath.IsAbs(dir) {
				return "", fmt.Errorf("TETHER_LAUNCHAGENTS_DIR %q must be an absolute path", dir)
			}
			return filepath.Join(filepath.Clean(dir), LaunchAgentPlistFilename), nil
		}
	}
	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}
	uh, err := userHomeDir()
	if err != nil || strings.TrimSpace(uh) == "" {
		return "", fmt.Errorf("resolve user home for LaunchAgents: %w", err)
	}
	return filepath.Join(filepath.Clean(uh), "Library", "LaunchAgents", LaunchAgentPlistFilename), nil
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

// BuildLaunchAgentPlist renders the macOS LaunchAgent XML property list for `tether daemon run`.
func BuildLaunchAgentPlist(exePath, tetherHome, userHome string) []byte {
	cleanHome := filepath.Clean(tetherHome)
	cleanUserHome := filepath.Clean(userHome)
	logPath := filepath.Join(cleanHome, "logs", "daemon.log")
	loginPath := strings.Join([]string{
		filepath.Join(cleanUserHome, ".local", "share", "mise", "shims"),
		filepath.Join(cleanUserHome, ".local", "bin"),
		filepath.Join(cleanUserHome, "go", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
		"/usr/sbin",
		"/sbin",
	}, ":")

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	b.WriteString(`<dict>` + "\n")
	_, _ = fmt.Fprintf(&b, "  <key>Label</key>\n  <string>%s</string>\n", xmlEscape(LaunchAgentLabel))
	b.WriteString("  <key>ProgramArguments</key>\n  <array>\n")
	_, _ = fmt.Fprintf(&b, "    <string>%s</string>\n", xmlEscape(exePath))
	b.WriteString("    <string>daemon</string>\n")
	b.WriteString("    <string>run</string>\n")
	b.WriteString("  </array>\n")
	b.WriteString("  <key>EnvironmentVariables</key>\n  <dict>\n")
	_, _ = fmt.Fprintf(&b, "    <key>HOME</key>\n    <string>%s</string>\n", xmlEscape(cleanUserHome))
	_, _ = fmt.Fprintf(&b, "    <key>TETHER_HOME</key>\n    <string>%s</string>\n", xmlEscape(cleanHome))
	_, _ = fmt.Fprintf(&b, "    <key>PATH</key>\n    <string>%s</string>\n", xmlEscape(loginPath))
	b.WriteString("  </dict>\n")
	b.WriteString("  <key>RunAtLoad</key>\n  <true/>\n")
	b.WriteString("  <key>KeepAlive</key>\n  <true/>\n")
	b.WriteString("  <key>WorkingDirectory</key>\n  <string>/tmp</string>\n")
	_, _ = fmt.Fprintf(&b, "  <key>StandardOutPath</key>\n  <string>%s</string>\n", xmlEscape(logPath))
	_, _ = fmt.Fprintf(&b, "  <key>StandardErrorPath</key>\n  <string>%s</string>\n", xmlEscape(logPath))
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

// IsLaunchAgentInstalledForHome reports whether xyz.rootkernel.tether.plist exists and targets `home` (never matching unrelated isolated test homes).
func IsLaunchAgentInstalledForHome(home string, getenv func(string) string, userHomeDir func() (string, error)) (string, bool) {
	plistPath, err := ResolveLaunchAgentPlistPath(getenv, userHomeDir)
	if err != nil {
		return "", false
	}
	fi, err := os.Lstat(plistPath)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return plistPath, false
	}
	raw, err := os.ReadFile(plistPath)
	if err != nil {
		return plistPath, false
	}
	needle := "<key>TETHER_HOME</key>\n    <string>" + xmlEscape(filepath.Clean(home)) + "</string>"
	return plistPath, bytes.Contains(raw, []byte(needle))
}

func writeFileAtomic0644(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if fi, err := os.Lstat(target); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlinked plist target %s", target)
	}
	tmp, err := os.CreateTemp(dir, ".tether-plist-*")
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
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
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
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func waitForDaemonRunning(home, version string, excludePID int) (StatusInfo, error) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := ProbeStatus(home, version)
		if err == nil && cur.ServiceState == "running" && (excludePID <= 0 || cur.PID != excludePID) {
			return cur, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return StatusInfo{}, errors.New("timed out waiting for launchd-supervised tether daemon readiness")
}

// InstallLaunchAgent writes xyz.rootkernel.tether.plist, loads it via launchctl bootstrap + kickstart, and waits for UDS readiness.
func InstallLaunchAgent(ctx context.Context, home, version, exePath string, getenv func(string) string, userHomeDir func() (string, error), runner CommandRunner) (string, StatusInfo, error) {
	if runner == nil {
		runner = DefaultCommandRunner
	}
	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}
	plistPath, err := ResolveLaunchAgentPlistPath(getenv, userHomeDir)
	if err != nil {
		return "", StatusInfo{}, err
	}
	uh, err := userHomeDir()
	if err != nil || strings.TrimSpace(uh) == "" {
		return "", StatusInfo{}, fmt.Errorf("resolve user home: %w", err)
	}
	if exePath == "" {
		exePath, err = os.Executable()
		if err != nil {
			return "", StatusInfo{}, fmt.Errorf("resolve executable: %w", err)
		}
	}
	if resolvedExe, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil {
		exePath = resolvedExe
	}

	if err := os.MkdirAll(filepath.Join(home, "run"), 0o700); err != nil {
		return "", StatusInfo{}, err
	}
	if err := os.MkdirAll(filepath.Join(home, "logs"), 0o700); err != nil {
		return "", StatusInfo{}, err
	}

	bin := launchctlBin(getenv)
	env := ScrubEnv(os.Environ())
	domainTarget := launchctlGUIDomain()
	serviceTarget := launchctlServiceTarget()

	// Unload any previous LaunchAgent revision and drain any unmanaged background daemon before bootstrapping.
	_, _, _ = runner(ctx, bin, []string{"bootout", domainTarget, plistPath}, env)
	_, _, _ = StopBackground(home, version)

	plistBytes := BuildLaunchAgentPlist(exePath, home, uh)
	if err := writeFileAtomic0644(plistPath, plistBytes); err != nil {
		return "", StatusInfo{}, err
	}

	if _, stderr, bootErr := runner(ctx, bin, []string{"bootstrap", domainTarget, plistPath}, env); bootErr != nil {
		msg := firstNonEmptyStr(string(stderr), bootErr.Error())
		return plistPath, StatusInfo{}, fmt.Errorf("launchctl bootstrap failed: %s", msg)
	}
	if _, stderr, kickErr := runner(ctx, bin, []string{"kickstart", "-k", serviceTarget}, env); kickErr != nil {
		msg := firstNonEmptyStr(string(stderr), kickErr.Error())
		return plistPath, StatusInfo{}, fmt.Errorf("launchctl kickstart failed: %s", msg)
	}

	st, err := waitForDaemonRunning(home, version, 0)
	if err != nil {
		return plistPath, StatusInfo{}, err
	}
	return plistPath, st, nil
}

// UninstallLaunchAgent boots out xyz.rootkernel.tether, removes its plist, and stops any running daemon for home.
func UninstallLaunchAgent(ctx context.Context, home, version string, getenv func(string) string, userHomeDir func() (string, error), runner CommandRunner) (string, bool, error) {
	if runner == nil {
		runner = DefaultCommandRunner
	}
	plistPath, err := ResolveLaunchAgentPlistPath(getenv, userHomeDir)
	if err != nil {
		return "", false, err
	}
	bin := launchctlBin(getenv)
	env := ScrubEnv(os.Environ())
	_, _, _ = runner(ctx, bin, []string{"bootout", launchctlGUIDomain(), plistPath}, env)

	removed := false
	if _, statErr := os.Lstat(plistPath); statErr == nil {
		if rmErr := os.Remove(plistPath); rmErr != nil {
			return plistPath, false, rmErr
		}
		removed = true
	}
	_, _, _ = StopBackground(home, version)
	return plistPath, removed, nil
}

// StartManaged starts tether via launchd when xyz.rootkernel.tether.plist is installed for home (and no ephemeral --listen-addr override is set), falling back to StartBackground.
func StartManaged(ctx context.Context, home, version, exePath, listenOverride string, getenv func(string) string, userHomeDir func() (string, error), runner CommandRunner) (StatusInfo, bool, error) {
	if runner == nil {
		runner = DefaultCommandRunner
	}
	if plistPath, installed := IsLaunchAgentInstalledForHome(home, getenv, userHomeDir); installed && listenOverride == "" {
		st, err := ProbeStatus(home, version)
		if err == nil && st.ServiceState == "running" {
			return st, true, nil
		}
		bin := launchctlBin(getenv)
		env := ScrubEnv(os.Environ())
		_, _, _ = runner(ctx, bin, []string{"bootstrap", launchctlGUIDomain(), plistPath}, env)
		if _, stderr, kickErr := runner(ctx, bin, []string{"kickstart", launchctlServiceTarget()}, env); kickErr != nil {
			return StatusInfo{}, false, fmt.Errorf("launchctl kickstart failed: %s", firstNonEmptyStr(string(stderr), kickErr.Error()))
		}
		ready, err := waitForDaemonRunning(home, version, 0)
		return ready, false, err
	}
	return StartBackground(home, version, exePath, listenOverride)
}

// StopManaged unloads launchd KeepAlive supervision if installed for home and stops the running daemon cleanly.
func StopManaged(ctx context.Context, home, version string, getenv func(string) string, userHomeDir func() (string, error), runner CommandRunner) (StatusInfo, bool, error) {
	if runner == nil {
		runner = DefaultCommandRunner
	}
	if plistPath, installed := IsLaunchAgentInstalledForHome(home, getenv, userHomeDir); installed {
		_, _, _ = runner(ctx, launchctlBin(getenv), []string{"bootout", launchctlGUIDomain(), plistPath}, ScrubEnv(os.Environ()))
	}
	return StopBackground(home, version)
}

// RestartManaged reloads tether via `launchctl kickstart -k` when supervised by launchd for home, otherwise performing StopBackground + StartBackground.
func RestartManaged(ctx context.Context, home, version, exePath, listenOverride string, getenv func(string) string, userHomeDir func() (string, error), runner CommandRunner) (StatusInfo, error) {
	if runner == nil {
		runner = DefaultCommandRunner
	}
	if plistPath, installed := IsLaunchAgentInstalledForHome(home, getenv, userHomeDir); installed && listenOverride == "" {
		prev, _ := ProbeStatus(home, version)
		bin := launchctlBin(getenv)
		env := ScrubEnv(os.Environ())
		if prev.ServiceState != "running" {
			_, _, _ = runner(ctx, bin, []string{"bootstrap", launchctlGUIDomain(), plistPath}, env)
		}
		if _, stderr, kickErr := runner(ctx, bin, []string{"kickstart", "-k", launchctlServiceTarget()}, env); kickErr != nil {
			return StatusInfo{}, fmt.Errorf("launchctl kickstart -k failed: %s", firstNonEmptyStr(string(stderr), kickErr.Error()))
		}
		return waitForDaemonRunning(home, version, prev.PID)
	}
	if _, _, err := StopBackground(home, version); err != nil {
		return StatusInfo{}, err
	}
	st, _, err := StartBackground(home, version, exePath, listenOverride)
	return st, err
}

// AutoStartInstallErrorCode returns the canonical error code for auto-start installation failures on darwin.
func AutoStartInstallErrorCode() string {
	return "LAUNCHD_INSTALL_FAILED"
}

// AutoStartUninstallErrorCode returns the canonical error code for auto-start uninstallation failures on darwin.
func AutoStartUninstallErrorCode() string {
	return "LAUNCHD_UNINSTALL_FAILED"
}

// AutoStartPromptText returns the interactive setup prompt for darwin launchd installation.
func AutoStartPromptText() string {
	return "Install macOS launchd auto-start LaunchAgent (xyz.rootkernel.tether)? [Y/n]: "
}

// AutoStartInstallFields returns platform-specific JSON fields for `tether daemon install --json`.
func AutoStartInstallFields(res AutoStartResult) map[string]any {
	return map[string]any{
		"label":      res.Label,
		"plist_path": res.Path,
	}
}

// AutoStartUninstallFields returns platform-specific JSON fields for `tether daemon uninstall --json`.
func AutoStartUninstallFields(res AutoStartResult) map[string]any {
	return map[string]any{
		"plist_removed": res.Removed,
		"plist_path":    res.Path,
	}
}

// AutoStartInstalledMessage formats the human-readable output after installing auto-start on darwin.
func AutoStartInstalledMessage(res AutoStartResult) string {
	return fmt.Sprintf("installed LaunchAgent %s (pid=%d, listen=%s)\n", res.Path, res.Status.PID, res.Status.ListenAddr)
}

// AutoStartUninstalledMessage formats the human-readable output after uninstalling auto-start on darwin.
func AutoStartUninstalledMessage(res AutoStartResult) string {
	return fmt.Sprintf("uninstalled LaunchAgent %s\n", res.Path)
}

// AutoStartInstallWarning formats a non-fatal warning when interactive auto-start setup fails on darwin.
func AutoStartInstallWarning(err error) string {
	return fmt.Sprintf("tether: warning: launchd install failed (%v)\n", err)
}

// IsAutoStartInstalledForHome reports whether the darwin LaunchAgent is installed for home.
func IsAutoStartInstalledForHome(home string, getenv func(string) string, userHomeDir func() (string, error)) (string, bool) {
	return IsLaunchAgentInstalledForHome(home, getenv, userHomeDir)
}

// InstallAutoStart installs and starts the darwin LaunchAgent for home.
func InstallAutoStart(ctx context.Context, home, version, exePath string, getenv func(string) string, userHomeDir func() (string, error), runner CommandRunner) (AutoStartResult, error) {
	plistPath, st, err := InstallLaunchAgent(ctx, home, version, exePath, getenv, userHomeDir, runner)
	return AutoStartResult{
		Label:     LaunchAgentLabel,
		Path:      plistPath,
		ErrorCode: AutoStartInstallErrorCode(),
		Status:    st,
	}, err
}

// UninstallAutoStart stops and removes the darwin LaunchAgent for home.
func UninstallAutoStart(ctx context.Context, home, version string, getenv func(string) string, userHomeDir func() (string, error), runner CommandRunner) (AutoStartResult, error) {
	plistPath, removed, err := UninstallLaunchAgent(ctx, home, version, getenv, userHomeDir, runner)
	return AutoStartResult{
		Label:     LaunchAgentLabel,
		Path:      plistPath,
		ErrorCode: AutoStartUninstallErrorCode(),
		Removed:   removed,
	}, err
}
