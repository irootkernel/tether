package workspace

import (
	"bytes"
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

const (
	DefaultTermExecTimeoutSec = 60
	MaxTermExecTimeoutSec     = 300
	MaxTermExecOutputBytes    = 256 * 1024
)

// TermExecInput describes typed domain parameters for a bounded host command run.
type TermExecInput struct {
	Workspace       string `json:"workspace"`
	Command         string `json:"command"`
	TimeoutSec      int    `json:"timeout_sec"`
	AllowTaskCommit bool   `json:"allow_task_commit"`
}

// ExecRequest describes a bounded host command execution inside a resolved workspace directory.
type ExecRequest struct {
	WorkspaceDir    string
	Command         string
	Timeout         time.Duration
	Env             []string
	AuthorizeCommit bool
}

// ExecResult captures stdout, stderr, exit status, and timeout status from term_exec.
type ExecResult struct {
	Workspace       string `json:"workspace"`
	Command         string `json:"command"`
	ExitCode        int    `json:"exit_code"`
	TimedOut        bool   `json:"timed_out"`
	Stdout          string `json:"stdout"`
	Stderr          string `json:"stderr"`
	StdoutTruncated bool   `json:"stdout_truncated,omitempty"`
	StderrTruncated bool   `json:"stderr_truncated,omitempty"`
	DurationMs      int64  `json:"duration_ms"`
}

// CommandRunner executes an ExecRequest (injectable for pure in-memory unit tests under AQTEST-004).
type CommandRunner func(ctx context.Context, req ExecRequest) (ExecResult, error)

// SetCommandRunner overrides the subprocess runner on Manager for pure in-memory unit tests.
func (m *Manager) SetCommandRunner(fn CommandRunner) {
	m.cmdRunner = fn
}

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

// TermExec executes a bounded host command inside workspace_roots after verifying the Aquarium commit gate.
func (m *Manager) TermExec(ctx context.Context, in TermExecInput) (ExecResult, error) {
	if strings.TrimSpace(in.Command) == "" {
		return ExecResult{}, domain.NewError("INVALID_ARGUMENTS", "command must not be empty")
	}

	timeoutSec := in.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = DefaultTermExecTimeoutSec
	}
	if timeoutSec > MaxTermExecTimeoutSec {
		timeoutSec = MaxTermExecTimeoutSec
	}

	wsDir, roots, _, err := m.ResolveWorkspace(ctx, in.Workspace)
	if err != nil {
		return ExecResult{}, err
	}

	isRoadmap := IsAquariumRoadmapRepo(wsDir, roots)
	if gateErr := ValidateCommandCommitGate(in.Command, isRoadmap, in.AllowTaskCommit); gateErr != nil {
		return ExecResult{}, gateErr
	}

	runner := m.cmdRunner
	if runner == nil {
		runner = defaultHostCommandRunner
	}

	res, err := runner(ctx, ExecRequest{
		WorkspaceDir:    wsDir,
		Command:         in.Command,
		Timeout:         time.Duration(timeoutSec) * time.Second,
		Env:             m.BuildLoginEnv(in.AllowTaskCommit),
		AuthorizeCommit: in.AllowTaskCommit,
	})
	if err != nil {
		return ExecResult{}, err
	}
	res.Workspace = wsDir
	res.Command = in.Command
	return res, nil
}

type boundedBuffer struct {
	buf       bytes.Buffer
	maxBytes  int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	rem := b.maxBytes - b.buf.Len()
	if rem <= 0 {
		b.truncated = true
		return origLen, nil
	}
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		b.truncated = true
		return origLen, nil
	}
	_, _ = b.buf.Write(p)
	return origLen, nil
}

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
