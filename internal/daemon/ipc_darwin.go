//go:build darwin

package daemon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"tether/internal/config"
)

func listenControlPlane(home string) (net.Listener, func(), error) {
	sockPath := config.SocketPath(home)
	if fi, err := os.Lstat(sockPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || fi.IsDir() {
			return nil, nil, fmt.Errorf("refusing non-socket path at %s", sockPath)
		}
		if err := os.Remove(sockPath); err != nil {
			return nil, nil, fmt.Errorf("unlink stale socket %s: %w", sockPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}

	udsRawLn, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, nil, fmt.Errorf("listen unix %s: %w", sockPath, err)
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = udsRawLn.Close()
		_ = os.Remove(sockPath)
		return nil, nil, fmt.Errorf("chmod 0600 %s: %w", sockPath, err)
	}
	udsLn := wrapPeerCredListener(udsRawLn)
	cleanup := func() {
		_ = udsLn.Close()
		_ = os.Remove(sockPath)
	}
	return udsLn, cleanup, nil
}

// NewControlPlaneHTTPClient builds an HTTP client bound strictly to the local UDS control plane.
func NewControlPlaneHTTPClient(endpoint string, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", endpoint)
		},
		DisableKeepAlives: true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}

func controlPlaneExistsReadOnly(home string) bool {
	sockPath := config.SocketPath(home)
	fi, err := os.Lstat(sockPath)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 || fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm()&0o077 != 0 {
		return false
	}
	return true
}

// ProbeControlPlaneRunningReadOnly checks whether a live tether daemon responds on <TETHER_HOME>/run/tether.sock without mutating files.
func ProbeControlPlaneRunningReadOnly(home string) bool {
	if !controlPlaneExistsReadOnly(home) {
		return false
	}
	client := NewControlPlaneHTTPClient(config.SocketPath(home), 500*time.Millisecond)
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

func cleanupDeadControlPlaneRemnants(home string) {
	if _, statErr := os.Lstat(config.RunDir(home)); statErr == nil {
		_ = os.Remove(config.SocketPath(home))
		_ = os.Remove(config.PIDPath(home))
	}
}

func deadControlPlanePaths(home string) []string {
	return []string{config.SocketPath(home), config.PIDPath(home)}
}
