package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/herdr"
	"tether/internal/mcp"
	"tether/internal/oauth"
	"tether/internal/room"
	"tether/internal/tide"
	"tether/internal/workspace"
)

// DefaultDaemonHooks returns the runtime UDS and loopback HTTP route hooks wired into `tether daemon run`.
var DefaultDaemonHooks = func(home string) (daemon.Hooks, error) {
	oauthProvider := oauth.NewProvider(home, nil)
	audit := oauth.NewAuditLogger(home, nil)
	mcpServer := mcp.NewServer(Version, oauthProvider.VerifyBearerToken, audit.Log)

	wsMgr := workspace.NewManager(func() (config.Config, error) {
		cfg, _, err := config.Show(home)
		return cfg, err
	}, nil, nil)
	mcpServer.RegisterTool("workspace_list", wsMgr.HandleWorkspaceList)
	mcpServer.RegisterTool("fs_read", wsMgr.HandleFSRead)
	mcpServer.RegisterTool("fs_edit", wsMgr.HandleFSEdit)
	mcpServer.RegisterTool("term_exec", wsMgr.HandleTermExec)
	mcpServer.RegisterTool("aquarium_load", wsMgr.HandleAquariumLoad)

	herdrMgr := herdr.NewManager(home, wsMgr, nil, nil, nil)
	mcpServer.RegisterTool("herdr_list", herdrMgr.HandleList)
	mcpServer.RegisterTool("herdr_open", herdrMgr.HandleOpen)
	mcpServer.RegisterTool("herdr_read", herdrMgr.HandleRead)
	mcpServer.RegisterTool("herdr_send", herdrMgr.HandleSend)
	mcpServer.RegisterTool("herdr_close", herdrMgr.HandleClose)

	roomBroker := room.NewBroker(home, nil, nil)
	mcpServer.RegisterTool("room_turn", roomBroker.HandleMCPTurn)
	mcpServer.RegisterTool("room_wait", roomBroker.HandleMCPWait)

	return daemon.Hooks{
		RegisterUDS: func(mux *http.ServeMux) {
			oauthProvider.RegisterUDS(mux)
			roomBroker.RegisterUDS(mux)
		},
		RegisterHTTP: func(mux *http.ServeMux) {
			oauthProvider.RegisterHTTP(mux)
			mcpServer.RegisterHTTP(mux)
		},
	}, nil
}

func runDaemon(args []string, jsonMode bool, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	var (
		action         string
		listenOverride string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--listen-addr":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--listen-addr requires a loopback host:port value")
			}
			i++
			listenOverride = args[i]
		case strings.HasPrefix(tok, "--listen-addr="):
			listenOverride = strings.TrimPrefix(tok, "--listen-addr=")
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
		return usageError(stdout, stderr, jsonMode, "expected daemon action: run, start, stop, restart, or status")
	}
	if listenOverride != "" && action != "run" && action != "start" && action != "restart" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--listen-addr is not supported with `daemon %s`", action))
	}

	switch action {
	case "run", "start", "stop", "restart", "status":
	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown daemon action %q (expected run, start, stop, restart, or status)", action))
	}

	home, err := config.ResolveHome(getenv, userHomeDir)
	if err != nil {
		return runtimeError(stdout, stderr, jsonMode, "HOME_RESOLUTION_FAILED", err.Error())
	}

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
			_, _ = fmt.Fprintf(stdout, "tether daemon: running (pid=%d, socket=%s, listen=%s)\n", st.PID, st.SocketPath, st.ListenAddr)
		} else {
			_, _ = fmt.Fprintf(stdout, "tether daemon: stopped (socket=%s, listen=%s)\n", st.SocketPath, st.ListenAddr)
		}
		return 0

	case "run":
		hooks, err := DefaultDaemonHooks(home)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_INIT_FAILED", err.Error())
		}
		if err := daemon.Run(context.Background(), home, Version, listenOverride, hooks); err != nil {
			code := "DAEMON_RUN_FAILED"
			if errors.Is(err, daemon.ErrAlreadyRunning) {
				code = "DAEMON_ALREADY_RUNNING"
			}
			return runtimeError(stdout, stderr, jsonMode, code, err.Error())
		}
		return 0

	case "start":
		st, already, err := daemon.StartBackground(home, Version, "", listenOverride)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_START_FAILED", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, map[string]any{
				"service_state":   st.ServiceState,
				"already_running": already,
				"pid":             st.PID,
				"socket_path":     st.SocketPath,
				"listen_addr":     st.ListenAddr,
			})
			return 0
		}
		if already {
			_, _ = fmt.Fprintf(stdout, "tether daemon already running (pid=%d, listen=%s)\n", st.PID, st.ListenAddr)
		} else {
			_, _ = fmt.Fprintf(stdout, "started tether daemon (pid=%d, listen=%s)\n", st.PID, st.ListenAddr)
		}
		return 0

	case "stop":
		st, already, err := daemon.StopBackground(home, Version)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_STOP_FAILED", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, map[string]any{
				"service_state":   st.ServiceState,
				"already_stopped": already,
				"socket_path":     st.SocketPath,
				"listen_addr":     st.ListenAddr,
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
		if _, _, err := daemon.StopBackground(home, Version); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_STOP_FAILED", err.Error())
		}
		st, _, err := daemon.StartBackground(home, Version, "", listenOverride)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_START_FAILED", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, map[string]any{
				"service_state": st.ServiceState,
				"restarted":     true,
				"pid":           st.PID,
				"socket_path":   st.SocketPath,
				"listen_addr":   st.ListenAddr,
			})
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "restarted tether daemon (pid=%d, listen=%s)\n", st.PID, st.ListenAddr)
		return 0

	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown daemon action %q", action))
	}
}
