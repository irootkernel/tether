package herdr

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/domain"
)

const (
	RuntimeCore = "core"

	DefaultSessionName = "default"
	defaultReadLines   = 80
	maxReadLines       = 500
)

var (
	sessionSlugRe  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	targetIDRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,63}$`)
	coreNameSlugRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
)

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func validateSession(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(s, "-") || !sessionSlugRe.MatchString(s) {
		return "", domain.NewError("INVALID_ARGUMENTS", fmt.Sprintf("invalid session %q (must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$)", raw))
	}
	return s, nil
}

func validateTargetID(raw string) (string, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", domain.NewError("INVALID_ARGUMENTS", "explicit target pane/terminal ID is required")
	}
	if strings.HasPrefix(target, "-") || !targetIDRe.MatchString(target) {
		return "", domain.NewError("INVALID_ARGUMENTS", fmt.Sprintf("invalid target pane/terminal ID %q", raw))
	}
	return target, nil
}

func clampReadLines(requested int, cfg config.Config) int {
	lines := requested
	if lines <= 0 {
		if cfg.ScrollbackLines > 0 {
			lines = cfg.ScrollbackLines
		} else {
			lines = defaultReadLines
		}
	}
	if lines < 1 {
		lines = 1
	}
	if lines > maxReadLines {
		lines = maxReadLines
	}
	return lines
}

// SessionInfo summarizes one discovered herdr-core session during `herdr_list`.
type SessionInfo struct {
	Runtime   string `json:"runtime"`
	Session   string `json:"session"`
	Default   bool   `json:"default,omitempty"`
	Reachable bool   `json:"reachable"`
	PaneCount int    `json:"pane_count"`
	Error     string `json:"error,omitempty"`
}

// PaneInfo normalizes a herdr-core terminal entry.
type PaneInfo struct {
	Target        string            `json:"target"`
	Runtime       string            `json:"runtime"`
	Session       string            `json:"session"`
	Name          string            `json:"name"`
	DisplayName   string            `json:"display_name,omitempty"`
	CWD           string            `json:"cwd"`
	OSC7501       string            `json:"osc_7501,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
	OwnedByTether bool              `json:"owned_by_tether"`
}

// ListPanesInput describes typed domain parameters for listing panes/terminals.
type ListPanesInput struct {
	Runtime string `json:"runtime"`
	Session string `json:"session"`
}

// ListPanesResult is the typed domain output for listing panes/terminals and discovered sessions.
type ListPanesResult struct {
	Runtime  string        `json:"runtime"`
	Sessions []SessionInfo `json:"sessions"`
	Panes    []PaneInfo    `json:"panes"`
}

// OpenPaneInput describes typed domain parameters for opening a herdr-core terminal.
type OpenPaneInput struct {
	Runtime   string `json:"runtime"`
	Session   string `json:"session"`
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
	Command   string `json:"command"`
}

// OpenRequest describes `Open` parameters after workspace resolution.
type OpenRequest struct {
	Session      string
	WorkspaceDir string
	Name         string
	Command      string
}

// ReadPaneInput describes typed domain parameters for reading scrollback.
type ReadPaneInput struct {
	Runtime string `json:"runtime"`
	Session string `json:"session"`
	Target  string `json:"target"`
	Lines   int    `json:"lines"`
}

// ReadRequest describes runtime-level scrollback parameters.
type ReadRequest struct {
	Session string
	Target  string
	Lines   int
}

// ReadResult returns bounded unwrapped scrollback lines from a pane or terminal.
type ReadResult struct {
	Target  string   `json:"target"`
	Runtime string   `json:"runtime"`
	Session string   `json:"session"`
	OSC7501 string   `json:"osc_7501,omitempty"`
	Lines   []string `json:"lines"`
	Text    string   `json:"text"`
}

// SendPaneInput describes typed domain parameters for sending input to a pane/terminal.
type SendPaneInput struct {
	Runtime       string `json:"runtime"`
	Session       string `json:"session"`
	Target        string `json:"target"`
	Input         string `json:"input"`
	Wait          bool   `json:"wait"`
	AllowExternal bool   `json:"allow_external"`
}

// SendRequest describes runtime-level send parameters.
type SendRequest struct {
	Session       string
	Target        string
	Input         string
	Wait          bool
	AllowExternal bool
}

// SendResult summarizes a pane input execution.
type SendResult struct {
	Target     string      `json:"target"`
	Runtime    string      `json:"runtime"`
	Session    string      `json:"session"`
	Sent       bool        `json:"sent"`
	Scrollback *ReadResult `json:"scrollback,omitempty"`
}

// ClosePaneInput describes typed domain parameters for closing a pane/terminal.
type ClosePaneInput struct {
	Runtime       string `json:"runtime"`
	Session       string `json:"session"`
	Target        string `json:"target"`
	AllowExternal bool   `json:"allow_external"`
}

// CloseRequest describes runtime-level close parameters.
type CloseRequest struct {
	Session       string
	Target        string
	AllowExternal bool
}

// CloseResult summarizes a pane close execution.
type CloseResult struct {
	Target  string `json:"target"`
	Runtime string `json:"runtime"`
	Session string `json:"session"`
	Closed  bool   `json:"closed"`
}

// Runtime abstracts `herdr-core` (`hc`) behind unified safety contracts.
type Runtime interface {
	Name() string
	DiscoverActiveSessions(ctx context.Context, cfg config.Config) ([]string, error)
	List(ctx context.Context, session string, roots []string, cfg config.Config) ([]SessionInfo, []PaneInfo, error)
	Open(ctx context.Context, req OpenRequest, roots []string, cfg config.Config) (PaneInfo, error)
	Read(ctx context.Context, req ReadRequest, roots []string, cfg config.Config) (ReadResult, error)
	Send(ctx context.Context, req SendRequest, roots []string, cfg config.Config) (SendResult, error)
	Close(ctx context.Context, req CloseRequest, roots []string, cfg config.Config) (CloseResult, error)
}

// CLIRunner executes an external `hc` CLI invocation (injectable for pure in-memory unit tests).
type CLIRunner func(ctx context.Context, bin string, args []string, env []string) ([]byte, []byte, error)

func defaultCLIRunner(ctx context.Context, bin string, args []string, env []string) ([]byte, []byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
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
	if len(extra) == 0 {
		return env
	}
	overrideKeys := make(map[string]struct{}, len(extra))
	for _, kv := range extra {
		if eq := strings.IndexByte(kv, '='); eq > 0 {
			overrideKeys[kv[:eq]] = struct{}{}
		}
	}
	filtered := make([]string, 0, len(env)+len(extra))
	for _, kv := range env {
		key := kv
		if eq := strings.IndexByte(kv, '='); eq >= 0 {
			key = kv[:eq]
		}
		if _, drop := overrideKeys[key]; drop {
			continue
		}
		filtered = append(filtered, kv)
	}
	return append(filtered, extra...)
}

func canonicalOrCleanPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(trimmed); err == nil {
		return filepath.Clean(real)
	}
	return filepath.Clean(trimmed)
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
	return isWithinRoots(canonicalOrCleanPath(trimmed), roots)
}

func isBlockedOSCStatus(osc string) bool {
	s := strings.ToLower(strings.TrimSpace(osc))
	return s == "blocked" || strings.HasPrefix(s, "blocked:")
}

// Manager dispatches transport-neutral `herdr` operations to the unified `herdr-core` (`hc`) runtime.
type Manager struct {
	wsPort domain.WorkspacePort
	getenv func(string) string
	core   Runtime
}

// NewManager constructs a transport-independent Herdr domain service backed by `herdr-core` (`hc`).
func NewManager(wsPort domain.WorkspacePort, getenv func(string) string, runner CLIRunner) *Manager {
	if getenv == nil {
		getenv = os.Getenv
	}
	if runner == nil {
		runner = defaultCLIRunner
	}
	return NewManagerWithRuntime(wsPort, getenv, NewCoreRuntime(getenv, runner))
}

// NewManagerWithRuntime constructs a Herdr domain service with an explicit Runtime (used by tests to inject seams).
func NewManagerWithRuntime(wsPort domain.WorkspacePort, getenv func(string) string, rt Runtime) *Manager {
	if getenv == nil {
		getenv = os.Getenv
	}
	if rt == nil {
		rt = NewCoreRuntime(getenv, nil)
	}
	return &Manager{
		wsPort: wsPort,
		getenv: getenv,
		core:   rt,
	}
}

func normalizeRuntime(requested string) (string, error) {
	if requested == "" {
		return RuntimeCore, nil
	}
	if requested != RuntimeCore {
		return "", domain.NewError("UNSUPPORTED_RUNTIME", fmt.Sprintf("unsupported herdr runtime %q (only \"core\" is supported)", requested))
	}
	return RuntimeCore, nil
}

// ListPanes lists workspace-scoped, agent, or tether-owned `herdr-core` terminals.
func (m *Manager) ListPanes(ctx context.Context, in ListPanesInput) (ListPanesResult, error) {
	if _, err := normalizeRuntime(in.Runtime); err != nil {
		return ListPanesResult{}, err
	}
	session, err := validateSession(in.Session)
	if err != nil {
		return ListPanesResult{}, err
	}
	roots, cfg, err := m.wsPort.CanonicalRoots()
	if err != nil {
		return ListPanesResult{}, err
	}
	sessions, panes, err := m.core.List(ctx, session, roots, cfg)
	if err != nil {
		return ListPanesResult{}, err
	}
	if sessions == nil {
		sessions = []SessionInfo{}
	}
	if panes == nil {
		panes = []PaneInfo{}
	}
	return ListPanesResult{
		Runtime:  RuntimeCore,
		Sessions: sessions,
		Panes:    panes,
	}, nil
}

// OpenPane opens a new tether-owned `herdr-core` terminal inside a resolved workspace.
func (m *Manager) OpenPane(ctx context.Context, in OpenPaneInput) (PaneInfo, error) {
	if _, err := normalizeRuntime(in.Runtime); err != nil {
		return PaneInfo{}, err
	}
	session, err := validateSession(in.Session)
	if err != nil {
		return PaneInfo{}, err
	}
	wsDir, roots, cfg, err := m.wsPort.ResolveWorkspace(ctx, in.Workspace)
	if err != nil {
		return PaneInfo{}, err
	}
	return m.core.Open(ctx, OpenRequest{
		Session:      session,
		WorkspaceDir: wsDir,
		Name:         in.Name,
		Command:      in.Command,
	}, roots, cfg)
}

// ReadPane reads bounded unwrapped scrollback from an explicit `herdr-core` terminal ID or name.
func (m *Manager) ReadPane(ctx context.Context, in ReadPaneInput) (ReadResult, error) {
	if _, err := normalizeRuntime(in.Runtime); err != nil {
		return ReadResult{}, err
	}
	session, err := validateSession(in.Session)
	if err != nil {
		return ReadResult{}, err
	}
	target, err := validateTargetID(in.Target)
	if err != nil {
		return ReadResult{}, err
	}
	roots, cfg, err := m.wsPort.CanonicalRoots()
	if err != nil {
		return ReadResult{}, err
	}
	return m.core.Read(ctx, ReadRequest{
		Session: session,
		Target:  target,
		Lines:   clampReadLines(in.Lines, cfg),
	}, roots, cfg)
}

// SendPane sends input to a tether-owned (or allow_external: true) `herdr-core` terminal.
func (m *Manager) SendPane(ctx context.Context, in SendPaneInput) (SendResult, error) {
	if _, err := normalizeRuntime(in.Runtime); err != nil {
		return SendResult{}, err
	}
	session, err := validateSession(in.Session)
	if err != nil {
		return SendResult{}, err
	}
	target, err := validateTargetID(in.Target)
	if err != nil {
		return SendResult{}, err
	}
	roots, cfg, err := m.wsPort.CanonicalRoots()
	if err != nil {
		return SendResult{}, err
	}
	return m.core.Send(ctx, SendRequest{
		Session:       session,
		Target:        target,
		Input:         in.Input,
		Wait:          in.Wait,
		AllowExternal: in.AllowExternal,
	}, roots, cfg)
}

// ClosePane closes a tether-owned (or allow_external: true) `herdr-core` terminal cleanly.
func (m *Manager) ClosePane(ctx context.Context, in ClosePaneInput) (CloseResult, error) {
	if _, err := normalizeRuntime(in.Runtime); err != nil {
		return CloseResult{}, err
	}
	session, err := validateSession(in.Session)
	if err != nil {
		return CloseResult{}, err
	}
	target, err := validateTargetID(in.Target)
	if err != nil {
		return CloseResult{}, err
	}
	roots, cfg, err := m.wsPort.CanonicalRoots()
	if err != nil {
		return CloseResult{}, err
	}
	return m.core.Close(ctx, CloseRequest{
		Session:       session,
		Target:        target,
		AllowExternal: in.AllowExternal,
	}, roots, cfg)
}
