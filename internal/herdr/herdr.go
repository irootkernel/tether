package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/mcp"
	"tether/internal/workspace"
)

const (
	RuntimeTUI  = "tui"
	RuntimeCore = "core"
)

// PaneInfo normalizes a herdr-tui pane or herdr-core terminal entry for MCP callers.
type PaneInfo struct {
	Target        string            `json:"target"`
	Runtime       string            `json:"runtime"`
	WorkspaceID   string            `json:"workspace_id,omitempty"`
	Name          string            `json:"name"`
	CWD           string            `json:"cwd"`
	ForegroundCWD string            `json:"foreground_cwd,omitempty"`
	OSC7501       string            `json:"osc_7501,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
	OwnedByTether bool              `json:"owned_by_tether"`
}

// OpenRequest describes `herdr_open` parameters after workspace resolution.
type OpenRequest struct {
	WorkspaceDir string
	WorkspaceID  string
	Name         string
	Command      string
}

// ReadRequest describes `herdr_read` parameters.
type ReadRequest struct {
	Target string
	Lines  int
}

// ReadResult returns bounded unwrapped scrollback lines from a pane or terminal.
type ReadResult struct {
	Target  string   `json:"target"`
	Runtime string   `json:"runtime"`
	OSC7501 string   `json:"osc_7501,omitempty"`
	Lines   []string `json:"lines"`
	Text    string   `json:"text"`
}

// SendRequest describes `herdr_send` parameters.
type SendRequest struct {
	Target        string
	Input         string
	Wait          bool
	AllowExternal bool
}

// SendResult summarizes a `herdr_send` execution.
type SendResult struct {
	Target     string      `json:"target"`
	Runtime    string      `json:"runtime"`
	Sent       bool        `json:"sent"`
	Scrollback *ReadResult `json:"scrollback,omitempty"`
}

// CloseRequest describes `herdr_close` parameters.
type CloseRequest struct {
	Target        string
	AllowExternal bool
}

// CloseResult summarizes a `herdr_close` execution.
type CloseResult struct {
	Target  string `json:"target"`
	Runtime string `json:"runtime"`
	Closed  bool   `json:"closed"`
}

// Runtime abstracts `herdr-tui` (`herdr`) and `herdr-core` (`hc`) behind unified safety contracts.
type Runtime interface {
	Name() string
	List(ctx context.Context, roots []string, cfg config.Config) ([]PaneInfo, error)
	Open(ctx context.Context, req OpenRequest, roots []string, cfg config.Config) (PaneInfo, error)
	Read(ctx context.Context, req ReadRequest, roots []string, cfg config.Config) (ReadResult, error)
	Send(ctx context.Context, req SendRequest, roots []string, cfg config.Config) (SendResult, error)
	Close(ctx context.Context, req CloseRequest, roots []string, cfg config.Config) (CloseResult, error)
}

// CLIRunner executes an external `herdr` or `hc` CLI invocation (injectable for pure in-memory unit tests).
type CLIRunner func(ctx context.Context, bin string, args []string, env []string) ([]byte, []byte, error)

func defaultCLIRunner(ctx context.Context, bin string, args []string, env []string) ([]byte, []byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func scrubbedRuntimeEnv(base []string, extra ...string) []string {
	env := daemon.ScrubEnv(base)
	return append(env, extra...)
}

func pathWithinRoots(p string, roots []string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || !filepath.IsAbs(trimmed) {
		return false
	}
	if real, err := filepath.EvalSymlinks(trimmed); err == nil {
		return workspace.IsWithinRoots(real, roots)
	}
	return workspace.IsWithinRoots(filepath.Clean(trimmed), roots)
}

// Manager dispatches the 5 `herdr_*` MCP tools across registered runtimes (`tui` default and `core`).
type Manager struct {
	wsMgr    *workspace.Manager
	runtimes map[string]Runtime
}

// NewManager constructs a unified Herdr MCP dispatcher with the herdr-tui adapter registered by default.
func NewManager(home string, wsMgr *workspace.Manager, getenv func(string) string, runner CLIRunner, clock func() time.Time) *Manager {
	if getenv == nil {
		getenv = os.Getenv
	}
	if runner == nil {
		runner = defaultCLIRunner
	}
	ledger := NewLedger(home, clock)
	tui := NewTUIRuntime(ledger, getenv, runner)
	core := NewCoreRuntime(getenv, runner)

	m := &Manager{
		wsMgr: wsMgr,
		runtimes: map[string]Runtime{
			RuntimeTUI:  tui,
			RuntimeCore: core,
		},
	}
	return m
}

// RegisterRuntime adds or replaces a named herdr runtime adapter (such as "core").
func (m *Manager) RegisterRuntime(rt Runtime) {
	m.runtimes[rt.Name()] = rt
}

func (m *Manager) selectRuntime(requested string, cfg config.Config) (Runtime, error) {
	name := strings.TrimSpace(requested)
	if name == "" {
		name = cfg.DefaultRuntime
	}
	if name == "" {
		name = RuntimeTUI
	}
	if name != RuntimeTUI && name != RuntimeCore {
		return nil, &mcp.ToolError{
			Code:    "HERDR_INVALID_RUNTIME",
			Message: fmt.Sprintf("unsupported herdr runtime %q (expected \"tui\" or \"core\")", name),
		}
	}
	rt, ok := m.runtimes[name]
	if !ok || rt == nil {
		return nil, &mcp.ToolError{
			Code:    "HERDR_RUNTIME_UNAVAILABLE",
			Message: fmt.Sprintf("herdr runtime %q is not enabled", name),
		}
	}
	return rt, nil
}

// HandleList implements the `herdr_list` MCP tool (`readOnlyHint: true`).
func (m *Manager) HandleList(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Runtime string `json:"runtime"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
		}
	}
	roots, cfg, err := m.wsMgr.CanonicalRoots()
	if err != nil {
		return nil, err
	}
	rt, err := m.selectRuntime(args.Runtime, cfg)
	if err != nil {
		return nil, err
	}
	panes, err := rt.List(ctx, roots, cfg)
	if err != nil {
		return nil, err
	}
	if panes == nil {
		panes = []PaneInfo{}
	}
	return map[string]any{
		"runtime": rt.Name(),
		"panes":   panes,
	}, nil
}

// HandleOpen implements the `herdr_open` MCP tool (`readOnlyHint: false`).
func (m *Manager) HandleOpen(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Runtime     string `json:"runtime"`
		Workspace   string `json:"workspace"`
		WorkspaceID string `json:"workspace_id"`
		Name        string `json:"name"`
		Command     string `json:"command"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	wsDir, roots, cfg, err := m.wsMgr.ResolveWorkspace(ctx, args.Workspace)
	if err != nil {
		return nil, err
	}
	rt, err := m.selectRuntime(args.Runtime, cfg)
	if err != nil {
		return nil, err
	}
	return rt.Open(ctx, OpenRequest{
		WorkspaceDir: wsDir,
		WorkspaceID:  args.WorkspaceID,
		Name:         args.Name,
		Command:      args.Command,
	}, roots, cfg)
}

// HandleRead implements the `herdr_read` MCP tool (`readOnlyHint: true`).
func (m *Manager) HandleRead(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Runtime string `json:"runtime"`
		Target  string `json:"target"`
		Lines   int    `json:"lines"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	if strings.TrimSpace(args.Target) == "" {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: "explicit target pane/terminal ID is required"}
	}
	roots, cfg, err := m.wsMgr.CanonicalRoots()
	if err != nil {
		return nil, err
	}
	rt, err := m.selectRuntime(args.Runtime, cfg)
	if err != nil {
		return nil, err
	}
	lines := args.Lines
	if lines <= 0 {
		lines = cfg.ScrollbackLines
	}
	if lines > 10000 {
		lines = 10000
	}
	return rt.Read(ctx, ReadRequest{
		Target: strings.TrimSpace(args.Target),
		Lines:  lines,
	}, roots, cfg)
}

// HandleSend implements the `herdr_send` MCP tool (`readOnlyHint: false`).
func (m *Manager) HandleSend(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Runtime       string `json:"runtime"`
		Target        string `json:"target"`
		Input         string `json:"input"`
		Wait          bool   `json:"wait"`
		AllowExternal bool   `json:"allow_external"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	if strings.TrimSpace(args.Target) == "" {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: "explicit target pane/terminal ID is required"}
	}
	roots, cfg, err := m.wsMgr.CanonicalRoots()
	if err != nil {
		return nil, err
	}
	rt, err := m.selectRuntime(args.Runtime, cfg)
	if err != nil {
		return nil, err
	}
	return rt.Send(ctx, SendRequest{
		Target:        strings.TrimSpace(args.Target),
		Input:         args.Input,
		Wait:          args.Wait,
		AllowExternal: args.AllowExternal,
	}, roots, cfg)
}

// HandleClose implements the `herdr_close` MCP tool (`readOnlyHint: false`, `destructiveHint: true`).
func (m *Manager) HandleClose(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Runtime       string `json:"runtime"`
		Target        string `json:"target"`
		AllowExternal bool   `json:"allow_external"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	if strings.TrimSpace(args.Target) == "" {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: "explicit target pane/terminal ID is required"}
	}
	roots, cfg, err := m.wsMgr.CanonicalRoots()
	if err != nil {
		return nil, err
	}
	rt, err := m.selectRuntime(args.Runtime, cfg)
	if err != nil {
		return nil, err
	}
	return rt.Close(ctx, CloseRequest{
		Target:        strings.TrimSpace(args.Target),
		AllowExternal: args.AllowExternal,
	}, roots, cfg)
}
