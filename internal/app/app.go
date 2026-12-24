package app

import (
	"io"
	"net/http"
	"os"

	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/herdr"
	"tether/internal/mcp"
	"tether/internal/oauth"
	"tether/internal/room"
	"tether/internal/workspace"
)

// BuildDaemonHooks composes all Tether domain services and wires them onto UDS and loopback HTTP transports.
func BuildDaemonHooks(home, version string) (daemon.Hooks, error) {
	oauthProvider := oauth.NewProvider(home, nil)
	audit := oauth.NewAuditLogger(home, nil)
	mcpServer := mcp.NewServer(version, oauthProvider.VerifyBearerToken, audit.Log)

	wsMgr := workspace.NewManager(func() (config.Config, error) {
		cfg, _, err := config.Show(home)
		return cfg, err
	}, nil, nil)
	herdrMgr := herdr.NewManager(home, wsMgr, nil, nil, nil)
	roomBroker := room.NewBroker(home, nil, nil)

	mcp.RegisterDomainTools(mcpServer, wsMgr, herdrMgr, roomBroker)

	return daemon.Hooks{
		RegisterUDS: func(mux *http.ServeMux) {
			oauthProvider.RegisterUDS(mux)
			RegisterRoomUDS(mux, roomBroker)
		},
		RegisterHTTP: func(mux *http.ServeMux) {
			oauthProvider.RegisterHTTP(mux)
			mcpServer.RegisterHTTP(mux)
		},
	}, nil
}

// Run executes the tether CLI wired with the production daemon composition root.
func Run(args []string, stdout, stderr io.Writer) int {
	return RunWithEnv(args, stdout, stderr, os.Getenv, os.UserHomeDir)
}

// RunWithEnv executes the tether CLI with injected environment resolvers and the production daemon composition root.
func RunWithEnv(args []string, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	return cli.RunWithHooks(args, stdout, stderr, getenv, userHomeDir, func(home string) (daemon.Hooks, error) {
		return BuildDaemonHooks(home, cli.Version)
	})
}
