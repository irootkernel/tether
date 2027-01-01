package workspace

import (
	"bytes"
	"context"
	"strings"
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
