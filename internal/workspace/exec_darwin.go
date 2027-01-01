//go:build darwin

package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"tether/internal/domain"
)

// BuildLoginEnv prepares a scrubbed host environment enriched with login/mise PATH entries.
func (m *Manager) BuildLoginEnv(authorizeCommit bool) []string {
	scrubbed := domain.ScrubProcessEnv(os.Environ())
	home, _ := m.homeDir()

	var pathVal string
	filtered := make([]string, 0, len(scrubbed)+4)
	for _, kv := range scrubbed {
		if strings.HasPrefix(kv, "PATH=") {
			pathVal = strings.TrimPrefix(kv, "PATH=")
			continue
		}
		if strings.HasPrefix(kv, "GIT_TERMINAL_PROMPT=") || strings.HasPrefix(kv, "AQUARIUM_COMMIT_GATE=") {
			continue
		}
		filtered = append(filtered, kv)
	}

	var preferred []string
	if home != "" {
		preferred = append(preferred,
			filepath.Join(home, ".local", "share", "mise", "shims"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, "go", "bin"),
		)
	}
	preferred = append(preferred, "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin")

	seen := make(map[string]struct{})
	var mergedPath []string
	for _, seg := range append(preferred, filepath.SplitList(pathVal)...) {
		if seg == "" {
			continue
		}
		if _, dup := seen[seg]; !dup {
			seen[seg] = struct{}{}
			mergedPath = append(mergedPath, seg)
		}
	}

	filtered = append(filtered,
		"PATH="+strings.Join(mergedPath, string(os.PathListSeparator)),
		"GIT_TERMINAL_PROMPT=0",
	)
	if authorizeCommit {
		filtered = append(filtered, "AQUARIUM_COMMIT_GATE=task-commit-v1")
	}
	return filtered
}

func configureHiddenCmd(_ *exec.Cmd) {}

func defaultHostCommandRunner(ctx context.Context, req ExecRequest) (ExecResult, error) {
	shell := "/bin/zsh"
	shellArgs := []string{"-lc", req.Command}
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
		shellArgs = []string{"-c", req.Command}
	}

	start := time.Now()
	execCtx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	cmd := exec.Command(shell, shellArgs...)
	cmd.Dir = req.WorkspaceDir
	cmd.Env = req.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	outBuf := &boundedBuffer{maxBytes: MaxTermExecOutputBytes}
	errBuf := &boundedBuffer{maxBytes: MaxTermExecOutputBytes}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf

	if err := cmd.Start(); err != nil {
		return ExecResult{}, fmt.Errorf("start command: %w", err)
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	timedOut := false
	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-execCtx.Done():
		timedOut = errors.Is(execCtx.Err(), context.DeadlineExceeded)
		if cmd.Process != nil {
			pgid := cmd.Process.Pid
			_ = syscall.Kill(-pgid, syscall.SIGTERM)
			select {
			case waitErr = <-waitCh:
			case <-time.After(250 * time.Millisecond):
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
				waitErr = <-waitCh
			}
		}
	}

	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	return ExecResult{
		Workspace:       req.WorkspaceDir,
		Command:         req.Command,
		ExitCode:        exitCode,
		TimedOut:        timedOut,
		Stdout:          outBuf.buf.String(),
		Stderr:          errBuf.buf.String(),
		StdoutTruncated: outBuf.truncated,
		StderrTruncated: errBuf.truncated,
		DurationMs:      time.Since(start).Milliseconds(),
	}, nil
}
