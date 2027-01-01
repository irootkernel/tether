package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/domain"
	"tether/internal/tide"
)

// DaemonHooksBuilder constructs UDS and HTTP route hooks for `tether daemon run` (injected from internal/app).
type DaemonHooksBuilder func(home string) (daemon.Hooks, error)

func applyDaemonFunnelPortConfig(ctx context.Context, home string, funnelPortOverride int, getenv func(string) string) (config.Config, error) {
	cfg, _, err := config.Show(home)
	if err != nil {
		return config.Config{}, err
	}
	if funnelPortOverride <= 0 {
		return cfg, nil
	}
	if err := daemon.ValidateFunnelPort(funnelPortOverride); err != nil {
		return config.Config{}, err
	}
	dnsName := ""
	if st, fErr := daemon.InspectFunnel(ctx, getenv, nil); fErr == nil {
		dnsName = st.DNSName
	}
	cfg.FunnelPort = funnelPortOverride
	if updated := daemon.RewritePublicBaseURLPort(cfg.PublicBaseURL, dnsName, funnelPortOverride); updated != "" {
		cfg.PublicBaseURL = updated
	}
	if err := cfg.Validate(); err != nil {
		return config.Config{}, err
	}
	if err := config.EnsureHomeDirs(home); err != nil {
		return config.Config{}, err
	}
	if err := config.WriteFileAtomic0600(config.ConfigPath(home), []byte(cfg.FormatFlatYAML())); err != nil {
		return config.Config{}, err
	}
	return cfg, nil
}

func maybeSyncFunnelForDaemon(ctx context.Context, cfg config.Config, actualListenAddr string, explicitPort int, noFunnel bool, getenv func(string) string) (*daemon.FunnelSyncReport, error) {
	if noFunnel {
		return nil, nil
	}
	if explicitPort <= 0 && strings.TrimSpace(cfg.PublicBaseURL) == "" {
		return nil, nil
	}
	lp, err := daemon.ExtractListenTCPPort(actualListenAddr)
	if err != nil {
		return nil, err
	}
	rep, err := daemon.SyncFunnel(ctx, cfg.FunnelPort, lp, getenv, nil)
	if err != nil {
		return nil, err
	}
	return &rep, nil
}

func runDaemon(args []string, jsonMode bool, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error), buildHooks DaemonHooksBuilder) int {
	var (
		action             string
		listenOverride     string
		homeOverride       string
		homeSet            bool
		daemonLog          bool
		funnelPortOverride int
		noFunnel           bool
		funnelOff          bool
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--no-funnel":
			noFunnel = true
		case tok == "--funnel-off":
			funnelOff = true
		case tok == "--daemon-log":
			daemonLog = true
		case tok == "--home":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--home requires an absolute directory path")
			}
			i++
			homeOverride = args[i]
			homeSet = true
		case strings.HasPrefix(tok, "--home="):
			homeOverride = strings.TrimPrefix(tok, "--home=")
			homeSet = true
		case tok == "--listen-addr":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--listen-addr requires a loopback host:port value")
			}
			i++
			listenOverride = args[i]
		case strings.HasPrefix(tok, "--listen-addr="):
			listenOverride = strings.TrimPrefix(tok, "--listen-addr=")
		case tok == "--funnel-port":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--funnel-port requires 443, 8443, or 10000")
			}
			i++
			p, pErr := strconv.Atoi(args[i])
			if pErr != nil || daemon.ValidateFunnelPort(p) != nil {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("invalid --funnel-port %q (expected 443, 8443, or 10000)", args[i]))
			}
			funnelPortOverride = p
		case strings.HasPrefix(tok, "--funnel-port="):
			rawP := strings.TrimPrefix(tok, "--funnel-port=")
			p, pErr := strconv.Atoi(rawP)
			if pErr != nil || daemon.ValidateFunnelPort(p) != nil {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("invalid --funnel-port %q (expected 443, 8443, or 10000)", rawP))
			}
			funnelPortOverride = p
		case strings.HasPrefix(tok, "-"):
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for daemon", tok))
		default:
			if action != "" {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected extra argument %q for daemon", tok))
			}
			action = tok
		}
	}

	if action == "" {
		return usageError(stdout, stderr, jsonMode, "expected daemon action: run, start, stop, restart, status, install, or uninstall")
	}
	if homeSet && action != "run" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--home is only supported with `daemon run` (got %q)", action))
	}
	if daemonLog && action != "run" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--daemon-log is only supported with `daemon run` (got %q)", action))
	}
	if homeSet {
		if !filepath.IsAbs(homeOverride) {
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--home must be an absolute directory path (got %q)", homeOverride))
		}
		homeOverride = filepath.Clean(homeOverride)
	}
	if listenOverride != "" && action != "run" && action != "start" && action != "restart" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--listen-addr is not supported with `daemon %s`", action))
	}
	if (funnelPortOverride > 0 || noFunnel) && action != "start" && action != "restart" && action != "install" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--funnel-port and --no-funnel are only supported with `daemon start|restart|install` (got %q)", action))
	}
	if funnelOff && action != "stop" && action != "uninstall" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--funnel-off is only supported with `daemon stop|uninstall` (got %q)", action))
	}
	if funnelPortOverride > 0 && noFunnel {
		return usageError(stdout, stderr, jsonMode, "--funnel-port and --no-funnel cannot be combined")
	}

	switch action {
	case "run", "start", "stop", "restart", "status", "install", "uninstall":
	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown daemon action %q (expected run, start, stop, restart, status, install, or uninstall)", action))
	}

	var (
		home string
		err  error
	)
	if homeSet {
		home = homeOverride
	} else {
		home, err = config.ResolveHome(getenv, userHomeDir)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "HOME_RESOLUTION_FAILED", err.Error())
		}
	}
	ctx := context.Background()

	switch action {
	case "status":
		st, err := daemon.ProbeStatus(home, Version)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_STATUS_FAILED", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, st)
			return 0
		}
		if st.ServiceState == "running" {
			_, _ = fmt.Fprintf(stdout, "tether daemon: running (socket: %s, pid: %d)\n", st.SocketPath, st.PID)
		} else {
			_, _ = fmt.Fprintf(stdout, "tether daemon: stopped (socket: %s)\n", st.SocketPath)
		}
		return 0

	case "run":
		if daemonLog {
			if err := config.EnsureHomeDirs(home, "logs"); err != nil {
				return runtimeError(stdout, stderr, jsonMode, "DAEMON_LOG_FAILED", err.Error())
			}
			logFile, err := config.OpenFileAppend0600(config.DaemonLogPath(home))
			if err != nil {
				return runtimeError(stdout, stderr, jsonMode, "DAEMON_LOG_FAILED", err.Error())
			}
			defer func() { _ = logFile.Close() }()
			stdout = logFile
			stderr = logFile
		}
		if _, _, err := config.ValidateSocketBudget(home); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "HOME_RESOLUTION_FAILED", err.Error())
		}
		if buildHooks == nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_INIT_FAILED", "daemon hooks builder is not configured")
		}
		if homeOverride != "" {
			_ = os.Setenv("TETHER_HOME", home)
		}
		hooks, err := buildHooks(home)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_INIT_FAILED", err.Error())
		}
		if err := daemon.Run(ctx, home, Version, listenOverride, hooks); err != nil {
			code := "DAEMON_RUN_FAILED"
			if errors.Is(err, daemon.ErrAlreadyRunning) {
				code = "DAEMON_ALREADY_RUNNING"
			}
			return runtimeError(stdout, stderr, jsonMode, code, err.Error())
		}
		return 0

	case "start":
		cfg, cfgErr := applyDaemonFunnelPortConfig(ctx, home, funnelPortOverride, getenv)
		if cfgErr != nil {
			return runtimeError(stdout, stderr, jsonMode, "CONFIG_INVALID", cfgErr.Error())
		}
		if funnelPortOverride > 0 && !noFunnel {
			addrForCheck := cfg.ListenAddr
			if listenOverride != "" {
				addrForCheck = listenOverride
			}
			if lp, lpErr := daemon.ExtractListenTCPPort(addrForCheck); lpErr == nil {
				if _, fErr := daemon.SyncFunnel(ctx, cfg.FunnelPort, lp, getenv, nil); fErr != nil {
					code := "FUNNEL_SYNC_FAILED"
					if de, ok := domain.AsError(fErr); ok {
						code = de.Code
					}
					return runtimeError(stdout, stderr, jsonMode, code, fErr.Error())
				}
			}
		}

		st, already, err := daemon.StartManaged(ctx, home, Version, "", listenOverride, getenv, userHomeDir, nil)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_START_FAILED", err.Error())
		}
		var funnelRep *daemon.FunnelSyncReport
		if funnelPortOverride == 0 {
			fRep, fErr := maybeSyncFunnelForDaemon(ctx, cfg, st.ListenAddr, 0, noFunnel, getenv)
			if fErr != nil {
				code := "FUNNEL_SYNC_FAILED"
				if de, ok := domain.AsError(fErr); ok {
					code = de.Code
				}
				return runtimeError(stdout, stderr, jsonMode, code, fErr.Error())
			}
			funnelRep = fRep
		}

		if jsonMode {
			payload := map[string]any{
				"service_state":   st.ServiceState,
				"already_running": already,
				"pid":             st.PID,
				"socket_path":     st.SocketPath,
				"listen_addr":     st.ListenAddr,
			}
			if funnelRep != nil {
				payload["funnel"] = funnelRep
			}
			_ = tide.WriteEnvelopeOK(stdout, payload)
			return 0
		}
		if already {
			_, _ = fmt.Fprintf(stdout, "tether daemon already running (pid=%d, listen=%s)\n", st.PID, st.ListenAddr)
		} else {
			_, _ = fmt.Fprintf(stdout, "started tether daemon (pid=%d, listen=%s)\n", st.PID, st.ListenAddr)
		}
		return 0

	case "stop":
		cfg, _, _ := config.Show(home)
		st, already, err := daemon.StopManaged(ctx, home, Version, getenv, userHomeDir, nil)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_STOP_FAILED", err.Error())
		}
		funnelDisabled := false
		if funnelOff {
			if lp, lpErr := daemon.ExtractListenTCPPort(cfg.ListenAddr); lpErr == nil {
				disabled, fErr := daemon.DisableFunnel(ctx, cfg.FunnelPort, lp, getenv, nil)
				if fErr != nil {
					return runtimeError(stdout, stderr, jsonMode, "FUNNEL_DISABLE_FAILED", fErr.Error())
				}
				funnelDisabled = disabled
			}
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, map[string]any{
				"service_state":   st.ServiceState,
				"already_stopped": already,
				"socket_path":     st.SocketPath,
				"listen_addr":     st.ListenAddr,
				"funnel_disabled": funnelDisabled,
			})
			return 0
		}
		if already {
			_, _ = io.WriteString(stdout, "tether daemon already stopped\n")
		} else {
			_, _ = io.WriteString(stdout, "stopped tether daemon\n")
		}
		return 0

	case "restart":
		prevCfg, _, cfgLoadErr := config.Show(home)
		if cfgLoadErr != nil {
			return runtimeError(stdout, stderr, jsonMode, "CONFIG_INVALID", cfgLoadErr.Error())
		}
		targetCfg := prevCfg
		if funnelPortOverride > 0 && !noFunnel {
			addrForCheck := prevCfg.ListenAddr
			if listenOverride != "" {
				addrForCheck = listenOverride
			}
			if lp, lpErr := daemon.ExtractListenTCPPort(addrForCheck); lpErr == nil {
				if _, fErr := daemon.SyncFunnel(ctx, funnelPortOverride, lp, getenv, nil); fErr != nil {
					code := "FUNNEL_SYNC_FAILED"
					if de, ok := domain.AsError(fErr); ok {
						code = de.Code
					}
					return runtimeError(stdout, stderr, jsonMode, code, fErr.Error())
				}
			}
		}
		if funnelPortOverride > 0 {
			updatedCfg, uErr := applyDaemonFunnelPortConfig(ctx, home, funnelPortOverride, getenv)
			if uErr != nil {
				return runtimeError(stdout, stderr, jsonMode, "CONFIG_INVALID", uErr.Error())
			}
			targetCfg = updatedCfg
		}

		st, err := daemon.RestartManaged(ctx, home, Version, "", listenOverride, getenv, userHomeDir, nil)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_RESTART_FAILED", err.Error())
		}

		var funnelRep *daemon.FunnelSyncReport
		if funnelPortOverride == 0 {
			fRep, fErr := maybeSyncFunnelForDaemon(ctx, targetCfg, st.ListenAddr, 0, noFunnel, getenv)
			if fErr != nil {
				code := "FUNNEL_SYNC_FAILED"
				if de, ok := domain.AsError(fErr); ok {
					code = de.Code
				}
				return runtimeError(stdout, stderr, jsonMode, code, fErr.Error())
			}
			funnelRep = fRep
		} else if !noFunnel {
			lp, _ := daemon.ExtractListenTCPPort(st.ListenAddr)
			funnelRep = &daemon.FunnelSyncReport{
				Applied:       true,
				FunnelPort:    targetCfg.FunnelPort,
				ListenPort:    lp,
				PublicBaseURL: targetCfg.PublicBaseURL,
			}
		}

		if jsonMode {
			payload := map[string]any{
				"service_state":   st.ServiceState,
				"restarted":       true,
				"pid":             st.PID,
				"socket_path":     st.SocketPath,
				"listen_addr":     st.ListenAddr,
				"funnel_port":     targetCfg.FunnelPort,
				"public_base_url": targetCfg.PublicBaseURL,
			}
			if funnelRep != nil {
				payload["funnel"] = funnelRep
			}
			_ = tide.WriteEnvelopeOK(stdout, payload)
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "restarted tether daemon (pid=%d, listen=%s)\n", st.PID, st.ListenAddr)
		return 0

	case "install":
		cfg, cfgErr := applyDaemonFunnelPortConfig(ctx, home, funnelPortOverride, getenv)
		if cfgErr != nil {
			return runtimeError(stdout, stderr, jsonMode, "CONFIG_INVALID", cfgErr.Error())
		}
		res, err := daemon.InstallAutoStart(ctx, home, Version, "", getenv, userHomeDir, nil)
		if err != nil {
			errCode := res.ErrorCode
			if errCode == "" {
				errCode = daemon.AutoStartInstallErrorCode()
			}
			return runtimeError(stdout, stderr, jsonMode, errCode, err.Error())
		}
		st := res.Status
		funnelRep, fErr := maybeSyncFunnelForDaemon(ctx, cfg, st.ListenAddr, funnelPortOverride, noFunnel, getenv)
		if fErr != nil {
			code := "FUNNEL_SYNC_FAILED"
			if de, ok := domain.AsError(fErr); ok {
				code = de.Code
			}
			return runtimeError(stdout, stderr, jsonMode, code, fErr.Error())
		}
		if jsonMode {
			payload := map[string]any{
				"installed":     true,
				"service_state": st.ServiceState,
				"pid":           st.PID,
				"socket_path":   st.SocketPath,
				"listen_addr":   st.ListenAddr,
			}
			for k, v := range daemon.AutoStartInstallFields(res) {
				payload[k] = v
			}
			if funnelRep != nil {
				payload["funnel"] = funnelRep
			}
			_ = tide.WriteEnvelopeOK(stdout, payload)
			return 0
		}
		_, _ = io.WriteString(stdout, daemon.AutoStartInstalledMessage(res))
		return 0

	case "uninstall":
		cfg, _, _ := config.Show(home)
		res, err := daemon.UninstallAutoStart(ctx, home, Version, getenv, userHomeDir, nil)
		if err != nil {
			errCode := res.ErrorCode
			if errCode == "" {
				errCode = daemon.AutoStartUninstallErrorCode()
			}
			return runtimeError(stdout, stderr, jsonMode, errCode, err.Error())
		}
		funnelDisabled := false
		if funnelOff {
			if lp, lpErr := daemon.ExtractListenTCPPort(cfg.ListenAddr); lpErr == nil {
				disabled, fErr := daemon.DisableFunnel(ctx, cfg.FunnelPort, lp, getenv, nil)
				if fErr != nil {
					return runtimeError(stdout, stderr, jsonMode, "FUNNEL_DISABLE_FAILED", fErr.Error())
				}
				funnelDisabled = disabled
			}
		}
		if jsonMode {
			payload := map[string]any{
				"uninstalled":     true,
				"service_state":   "stopped",
				"funnel_disabled": funnelDisabled,
			}
			for k, v := range daemon.AutoStartUninstallFields(res) {
				payload[k] = v
			}
			_ = tide.WriteEnvelopeOK(stdout, payload)
			return 0
		}
		_, _ = io.WriteString(stdout, daemon.AutoStartUninstalledMessage(res))
		return 0

	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown daemon action %q", action))
	}
}
