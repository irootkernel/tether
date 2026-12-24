package herdr

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/domain"
)

const (
	RuntimeTUI  = "tui"
	RuntimeCore = "core"
)

// PaneInfo normalizes a herdr-tui pane or herdr-core terminal entry.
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

// ListPanesInput describes typed domain parameters for listing panes/terminals.
type ListPanesInput struct {
	Runtime string `json:"runtime"`
}

// ListPanesResult is the typed domain output for listing panes/terminals.
type ListPanesResult struct {
	Runtime string     `json:"runtime"`
	Panes   []PaneInfo `json:"panes"`
}

// OpenPaneInput describes typed domain parameters for opening a pane/terminal.
type OpenPaneInput struct {
	Runtime     string `json:"runtime"`
	Workspace   string `json:"workspace"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Command     string `json:"command"`
}

// OpenRequest describes `Open` parameters after workspace resolution.
type OpenRequest struct {
	WorkspaceDir string
	WorkspaceID  string
	Name         string
	Command      string
}

// ReadPaneInput describes typed domain parameters for reading scrollback.
type ReadPaneInput struct {
	Runtime string `json:"runtime"`
	Target  string `json:"target"`
	Lines   int    `json:"lines"`
}

// ReadRequest describes runtime-level scrollback parameters.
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

// SendPaneInput describes typed domain parameters for sending input to a pane/terminal.
type SendPaneInput struct {
	Runtime       string `json:"runtime"`
	Target        string `json:"target"`
	Input         string `json:"input"`
	Wait          bool   `json:"wait"`
	AllowExternal bool   `json:"allow_external"`
}

// SendRequest describes runtime-level send parameters.
type SendRequest struct {
	Target        string
	Input         string
	Wait          bool
	AllowExternal bool
}

// SendResult summarizes a pane input execution.
type SendResult struct {
	Target     string      `json:"target"`
	Runtime    string      `json:"runtime"`
	Sent       bool        `json:"sent"`
	Scrollback *ReadResult `json:"scrollback,omitempty"`
}

// ClosePaneInput describes typed domain parameters for closing a pane/terminal.
type ClosePaneInput struct {
	Runtime       string `json:"runtime"`
	Target        string `json:"target"`
	AllowExternal bool   `json:"allow_external"`
}

// CloseRequest describes runtime-level close parameters.
type CloseRequest struct {
	Target        string
	AllowExternal bool
}

// CloseResult summarizes a pane close execution.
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
	env := domain.ScrubProcessEnv(base)
	return append(env, extra...)
}

func isWithinRoots(realTarget string, canonicalRoots []string) bool {
	realTarget = filepath.Clean(realTarget)
	for _, root := range canonicalRoots {
		root = filepath.Clean(root)
		if realTarget == root {
			return true
		}
		prefix := root + string(filepath.Separator)
		if root == string(filepath.Separator) {
			prefix = string(filepath.Separator)
		}
		if strings.HasPrefix(realTarget, prefix) {
			return true
		}
	}
	return false
}

func pathWithinRoots(p string, roots []string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || !filepath.IsAbs(trimmed) {
		return false
	}
	if real, err := filepath.EvalSymlinks(trimmed); err == nil {
		return isWithinRoots(real, roots)
	}
	return isWithinRoots(filepath.Clean(trimmed), roots)
}

// Manager dispatches transport-neutral `herdr` operations across registered runtimes (`tui` default and `core`).
type Manager struct {
	wsPort   domain.WorkspacePort
	runtimes map[string]Runtime
}

// NewManager constructs a transport-independent Herdr domain service with herdr-tui (default) and herdr-core (hc).
func NewManager(home string, wsPort domain.WorkspacePort, getenv func(string) string, runner CLIRunner, clock func() time.Time) *Manager {
	if getenv == nil {
		getenv = os.Getenv
	}
	if runner == nil {
		runner = defaultCLIRunner
	}
	ledger := NewLedger(home, clock)
	tui := NewTUIRuntime(ledger, getenv, runner)
	core := NewCoreRuntime(getenv, runner)

	return &Manager{
		wsPort: wsPort,
		runtimes: map[string]Runtime{
			RuntimeTUI:  tui,
			RuntimeCore: core,
		},
	}
}

// RegisterRuntime adds or replaces a named herdr runtime adapter.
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
		return nil, domain.NewError("HERDR_INVALID_RUNTIME", fmt.Sprintf("unsupported herdr runtime %q (expected \"tui\" or \"core\")", name))
	}
	rt, ok := m.runtimes[name]
	if !ok || rt == nil {
		return nil, domain.NewError("HERDR_RUNTIME_UNAVAILABLE", fmt.Sprintf("herdr runtime %q is not enabled", name))
	}
	return rt, nil
}

// ListPanes lists workspace-scoped or tether-owned panes/terminals on the selected runtime.
func (m *Manager) ListPanes(ctx context.Context, in ListPanesInput) (ListPanesResult, error) {
	roots, cfg, err := m.wsPort.CanonicalRoots()
	if err != nil {
		return ListPanesResult{}, err
	}
	rt, err := m.selectRuntime(in.Runtime, cfg)
	if err != nil {
		return ListPanesResult{}, err
	}
	panes, err := rt.List(ctx, roots, cfg)
	if err != nil {
		return ListPanesResult{}, err
	}
	if panes == nil {
		panes = []PaneInfo{}
	}
	return ListPanesResult{
		Runtime: rt.Name(),
		Panes:   panes,
	}, nil
}

// OpenPane opens a new tether-owned pane/terminal inside a resolved workspace.
func (m *Manager) OpenPane(ctx context.Context, in OpenPaneInput) (PaneInfo, error) {
	wsDir, roots, cfg, err := m.wsPort.ResolveWorkspace(ctx, in.Workspace)
	if err != nil {
		return PaneInfo{}, err
	}
	rt, err := m.selectRuntime(in.Runtime, cfg)
	if err != nil {
		return PaneInfo{}, err
	}
	return rt.Open(ctx, OpenRequest{
		WorkspaceDir: wsDir,
		WorkspaceID:  in.WorkspaceID,
		Name:         in.Name,
		Command:      in.Command,
	}, roots, cfg)
}

// ReadPane reads bounded unwrapped scrollback from an explicit pane/terminal ID.
func (m *Manager) ReadPane(ctx context.Context, in ReadPaneInput) (ReadResult, error) {
	target := strings.TrimSpace(in.Target)
	if target == "" {
		return ReadResult{}, domain.NewError("INVALID_ARGUMENTS", "explicit target pane/terminal ID is required")
	}
	roots, cfg, err := m.wsPort.CanonicalRoots()
	if err != nil {
		return ReadResult{}, err
	}
	rt, err := m.selectRuntime(in.Runtime, cfg)
	if err != nil {
		return ReadResult{}, err
	}
	lines := in.Lines
	if lines <= 0 {
		lines = cfg.ScrollbackLines
	}
	if lines > 10000 {
		lines = 10000
	}
	return rt.Read(ctx, ReadRequest{
		Target: target,
		Lines:  lines,
	}, roots, cfg)
}

// SendPane sends input to a tether-owned (or allow_external: true) pane/terminal.
func (m *Manager) SendPane(ctx context.Context, in SendPaneInput) (SendResult, error) {
	target := strings.TrimSpace(in.Target)
	if target == "" {
		return SendResult{}, domain.NewError("INVALID_ARGUMENTS", "explicit target pane/terminal ID is required")
	}
	roots, cfg, err := m.wsPort.CanonicalRoots()
	if err != nil {
		return SendResult{}, err
	}
	rt, err := m.selectRuntime(in.Runtime, cfg)
	if err != nil {
		return SendResult{}, err
	}
	return rt.Send(ctx, SendRequest{
		Target:        target,
		Input:         in.Input,
		Wait:          in.Wait,
		AllowExternal: in.AllowExternal,
	}, roots, cfg)
}

// ClosePane closes a tether-owned (or allow_external: true) pane/terminal cleanly.
func (m *Manager) ClosePane(ctx context.Context, in ClosePaneInput) (CloseResult, error) {
	target := strings.TrimSpace(in.Target)
	if target == "" {
		return CloseResult{}, domain.NewError("INVALID_ARGUMENTS", "explicit target pane/terminal ID is required")
	}
	roots, cfg, err := m.wsPort.CanonicalRoots()
	if err != nil {
		return CloseResult{}, err
	}
	rt, err := m.selectRuntime(in.Runtime, cfg)
	if err != nil {
		return CloseResult{}, err
	}
	return rt.Close(ctx, CloseRequest{
		Target:        target,
		AllowExternal: in.AllowExternal,
	}, roots, cfg)
}
