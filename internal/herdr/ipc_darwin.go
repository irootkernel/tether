//go:build darwin

package herdr

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func configureHiddenCmd(_ *exec.Cmd) {}

// coreSocketCandidates resolves the 5-level herdr-core socket precedence.
// When HC_SOCKET is explicitly set, only that single candidate is returned.
func coreSocketCandidates(session string, getenv func(string) string) (candidates []string, explicit bool) {
	if sock := strings.TrimSpace(getenv("HC_SOCKET")); sock != "" {
		return []string{sock}, true
	}

	sess := firstNonEmpty(session, getenv("HC_SESSION"), DefaultSessionName)

	if xdgState := strings.TrimSpace(getenv("XDG_STATE_HOME")); xdgState != "" && filepath.IsAbs(xdgState) {
		candidates = append(candidates, filepath.Join(xdgState, "herdr-core", sess, sess+".sock"))
	}
	if home := strings.TrimSpace(getenv("HOME")); home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "state", "herdr-core", sess, sess+".sock"),
			filepath.Join(home, "Library", "Application Support", "herdr-core", sess, sess+".sock"),
		)
	}
	if xdgRuntime := strings.TrimSpace(getenv("XDG_RUNTIME_DIR")); xdgRuntime != "" && filepath.IsAbs(xdgRuntime) {
		candidates = append(candidates, filepath.Join(xdgRuntime, "herdr-core", sess, sess+".sock"))
	} else {
		candidates = append(candidates, filepath.Join(os.TempDir(), "herdr-core", sess, sess+".sock"))
	}
	return candidates, false
}

func resolveCoreSocket(session string, getenv func(string) string) (string, error) {
	candidates, explicit := coreSocketCandidates(session, getenv)
	for _, cand := range candidates {
		fi, err := os.Lstat(cand)
		if err != nil {
			if explicit {
				return cand, fmt.Errorf("herdr-core socket %q is not accessible: %w", cand, err)
			}
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return cand, fmt.Errorf("refusing symlinked herdr-core socket %q", cand)
		}
		if fi.Mode()&os.ModeSocket == 0 {
			return cand, fmt.Errorf("herdr-core socket path %q is not a Unix domain socket", cand)
		}
		return cand, nil
	}
	return "", fmt.Errorf("no running herdr-core socket found for session %q", firstNonEmpty(session, getenv("HC_SESSION"), DefaultSessionName))
}

func dialCoreIPC(ctx context.Context, sockPath string) (net.Conn, error) {
	var dialer net.Dialer
	return dialer.DialContext(ctx, "unix", sockPath)
}

func resolveAirlockSocket(getenv func(string) string) string {
	if ah := strings.TrimSpace(getenv("AIRLOCK_HOME")); ah != "" {
		return filepath.Join(ah, "run", "airlock.sock")
	}
	if rkh := strings.TrimSpace(getenv("ROOT_KERNEL_HOME")); rkh != "" {
		return filepath.Join(rkh, "airlock", "run", "airlock.sock")
	}
	if home := strings.TrimSpace(getenv("HOME")); home != "" {
		return filepath.Join(home, ".root-kernel", "airlock", "run", "airlock.sock")
	}
	return ""
}

func isUsableAirlockEndpoint(sockPath string) bool {
	if sockPath == "" {
		return false
	}
	fi, err := os.Lstat(sockPath)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 || fi.Mode()&os.ModeSocket == 0 {
		return false
	}
	return true
}

func dialAirlockIPC(ctx context.Context, sockPath string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", sockPath)
}

func buildCoreShellArgv(cmdText string) []string {
	return []string{"/bin/zsh", "-lc", cmdText}
}
