package herdr

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"tether/internal/config"
	"tether/internal/domain"
)

// TUIRuntime implements Runtime against `herdr` (`TETHER_HERDR_BIN` seam) with `--no-focus`, explicit IDs, and ownership-ledger isolation.
type TUIRuntime struct {
	ledger *Ledger
	getenv func(string) string
	runner CLIRunner
}

// NewTUIRuntime creates a herdr-tui adapter.
func NewTUIRuntime(ledger *Ledger, getenv func(string) string, runner CLIRunner) *TUIRuntime {
	if getenv == nil {
		getenv = os.Getenv
	}
	if runner == nil {
		runner = defaultCLIRunner
	}
	return &TUIRuntime{
		ledger: ledger,
		getenv: getenv,
		runner: runner,
	}
}

func (r *TUIRuntime) Name() string { return RuntimeTUI }

func (r *TUIRuntime) binary() string {
	if b := strings.TrimSpace(r.getenv("TETHER_HERDR_BIN")); b != "" {
		return b
	}
	return "herdr"
}

func (r *TUIRuntime) execJSON(ctx context.Context, cfg config.Config, subArgs ...string) ([]byte, error) {
	var args []string
	if strings.TrimSpace(cfg.TUISession) != "" {
		args = append(args, "--session", strings.TrimSpace(cfg.TUISession))
	}
	args = append(args, subArgs...)
	args = append(args, "--json")

	env := scrubbedRuntimeEnv(os.Environ())
	stdout, stderr, err := r.runner(ctx, r.binary(), args, env)
	if err != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = err.Error()
		}
		return nil, domain.NewError("HERDR_TUI_EXEC_FAILED", fmt.Sprintf("herdr %s failed: %s", subArgs[0], msg))
	}
	return stdout, nil
}

type rawTUIPane struct {
	PaneID        string `json:"pane_id"`
	WorkspaceID   string `json:"workspace_id"`
	Title         string `json:"title"`
	Name          string `json:"name"`
	CWD           string `json:"cwd"`
	ForegroundCWD string `json:"foreground_cwd"`
	AgentStatus   string `json:"agent_status"`
	OSC7501       string `json:"osc_7501"`
}

func (p rawTUIPane) displayName() string {
	if p.Title != "" {
		return p.Title
	}
	return p.Name
}

func (p rawTUIPane) status() string {
	if p.OSC7501 != "" {
		return p.OSC7501
	}
	return p.AgentStatus
}

// List returns only herdr-tui panes inside workspace_roots or recorded in tether's ownership ledger.
func (r *TUIRuntime) List(ctx context.Context, roots []string, cfg config.Config) ([]PaneInfo, error) {
	ownedSet, err := r.ledger.Snapshot()
	if err != nil {
		return nil, err
	}
	stdout, err := r.execJSON(ctx, cfg, "list")
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Panes []rawTUIPane `json:"panes"`
	}
	if err := json.Unmarshal(stdout, &envelope); err != nil {
		if arrErr := json.Unmarshal(stdout, &envelope.Panes); arrErr != nil {
			return nil, fmt.Errorf("decode herdr list json: %w", err)
		}
	}

	var visible []PaneInfo
	for _, p := range envelope.Panes {
		if p.PaneID == "" {
			continue
		}
		_, owned := ownedSet[p.PaneID]
		inWorkspace := pathWithinRoots(p.CWD, roots) || pathWithinRoots(p.ForegroundCWD, roots)
		if !owned && !inWorkspace {
			continue
		}
		visible = append(visible, PaneInfo{
			Target:        p.PaneID,
			Runtime:       RuntimeTUI,
			WorkspaceID:   p.WorkspaceID,
			Name:          p.displayName(),
			CWD:           p.CWD,
			ForegroundCWD: p.ForegroundCWD,
			OSC7501:       p.status(),
			OwnedByTether: owned,
		})
	}
	return visible, nil
}

// Open spawns a new herdr-tui pane with `--no-focus` and an explicit `--workspace-id`, recording ownership in the ledger.
func (r *TUIRuntime) Open(ctx context.Context, req OpenRequest, _ []string, cfg config.Config) (PaneInfo, error) {
	wsID := strings.TrimSpace(req.WorkspaceID)
	if wsID == "" {
		wsID = "default"
	}

	argv := []string{
		"open",
		"--no-focus",
		"--workspace-id", wsID,
		"--cwd", req.WorkspaceDir,
	}
	if strings.TrimSpace(req.Name) != "" {
		argv = append(argv, "--title", strings.TrimSpace(req.Name))
	}
	if strings.TrimSpace(req.Command) != "" {
		argv = append(argv, "--command", req.Command)
	}

	stdout, err := r.execJSON(ctx, cfg, argv...)
	if err != nil {
		return PaneInfo{}, err
	}

	var created rawTUIPane
	if err := json.Unmarshal(stdout, &created); err != nil || created.PaneID == "" {
		return PaneInfo{}, domain.NewError("HERDR_TUI_PROTOCOL_ERROR", "herdr open did not return a valid pane_id")
	}

	if err := r.ledger.Record(created.PaneID, req.WorkspaceDir); err != nil {
		return PaneInfo{}, err
	}

	return PaneInfo{
		Target:        created.PaneID,
		Runtime:       RuntimeTUI,
		WorkspaceID:   wsID,
		Name:          created.displayName(),
		CWD:           req.WorkspaceDir,
		ForegroundCWD: created.ForegroundCWD,
		OSC7501:       created.status(),
		OwnedByTether: true,
	}, nil
}

func (r *TUIRuntime) verifyVisiblePane(ctx context.Context, target string, roots []string, cfg config.Config) (PaneInfo, error) {
	panes, err := r.List(ctx, roots, cfg)
	if err != nil {
		return PaneInfo{}, err
	}
	for _, p := range panes {
		if p.Target == target {
			return p, nil
		}
	}
	return PaneInfo{}, domain.NewError("HERDR_PANE_NOT_FOUND", fmt.Sprintf("herdr-tui pane %q was not found inside configured workspace_roots", target))
}

// Read returns bounded scrollback from a workspace-scoped or tether-owned herdr-tui pane (fast-pathing ledger-owned panes in 1 subprocess).
func (r *TUIRuntime) Read(ctx context.Context, req ReadRequest, roots []string, cfg config.Config) (ReadResult, error) {
	var oscStatus string
	if entry, owned, err := r.ledger.Lookup(req.Target); err != nil {
		return ReadResult{}, err
	} else if !owned || !pathWithinRoots(entry.Workspace, roots) {
		pane, visErr := r.verifyVisiblePane(ctx, req.Target, roots, cfg)
		if visErr != nil {
			return ReadResult{}, visErr
		}
		oscStatus = pane.OSC7501
	}

	stdout, err := r.execJSON(ctx, cfg,
		"read",
		"--pane-id", req.Target,
		"--lines", strconv.Itoa(req.Lines),
	)
	if err != nil {
		return ReadResult{}, err
	}

	var parsed struct {
		OSC7501 string   `json:"osc_7501"`
		Lines   []string `json:"lines"`
		Text    string   `json:"text"`
	}
	if err := json.Unmarshal(stdout, &parsed); err != nil {
		return ReadResult{}, fmt.Errorf("decode herdr read json: %w", err)
	}
	if parsed.Lines == nil {
		if parsed.Text != "" {
			parsed.Lines = strings.Split(parsed.Text, "\n")
		} else {
			parsed.Lines = []string{}
		}
	}
	if parsed.Text == "" && len(parsed.Lines) > 0 {
		parsed.Text = strings.Join(parsed.Lines, "\n")
	}
	if parsed.OSC7501 != "" {
		oscStatus = parsed.OSC7501
	}

	return ReadResult{
		Target:  req.Target,
		Runtime: RuntimeTUI,
		OSC7501: oscStatus,
		Lines:   parsed.Lines,
		Text:    parsed.Text,
	}, nil
}

// Send writes input to a tether-owned (or allow_external: true) herdr-tui pane using `--no-focus` (1-subprocess fast-path when owned).
func (r *TUIRuntime) Send(ctx context.Context, req SendRequest, roots []string, cfg config.Config) (SendResult, error) {
	entry, owned, err := r.ledger.Lookup(req.Target)
	if err != nil {
		return SendResult{}, err
	}
	if !owned && !req.AllowExternal {
		return SendResult{}, domain.NewError("HERDR_NOT_OWNED", fmt.Sprintf("herdr-tui pane %q is not owned by tether; pass allow_external=true to authorize mutating a non-owned pane", req.Target))
	}
	// Fast-path: ledger-owned panes whose recorded workspace lies inside roots skip the redundant `herdr list` subprocess.
	if !owned || !pathWithinRoots(entry.Workspace, roots) {
		if _, err := r.verifyVisiblePane(ctx, req.Target, roots, cfg); err != nil {
			return SendResult{}, err
		}
	}

	_, err = r.execJSON(ctx, cfg,
		"send",
		"--no-focus",
		"--pane-id", req.Target,
		"--input", req.Input,
	)
	if err != nil {
		return SendResult{}, err
	}

	res := SendResult{
		Target:  req.Target,
		Runtime: RuntimeTUI,
		Sent:    true,
	}
	if req.Wait {
		sb, readErr := r.Read(ctx, ReadRequest{Target: req.Target, Lines: cfg.ScrollbackLines}, roots, cfg)
		if readErr == nil {
			res.Scrollback = &sb
		}
	}
	return res, nil
}

// Close closes a tether-owned (or allow_external: true) herdr-tui pane using `--no-focus` (1-subprocess fast-path when owned).
func (r *TUIRuntime) Close(ctx context.Context, req CloseRequest, roots []string, cfg config.Config) (CloseResult, error) {
	entry, owned, err := r.ledger.Lookup(req.Target)
	if err != nil {
		return CloseResult{}, err
	}
	if !owned && !req.AllowExternal {
		return CloseResult{}, domain.NewError("HERDR_NOT_OWNED", fmt.Sprintf("herdr-tui pane %q is not owned by tether; pass allow_external=true to authorize closing a non-owned pane", req.Target))
	}
	if !owned || !pathWithinRoots(entry.Workspace, roots) {
		if _, err := r.verifyVisiblePane(ctx, req.Target, roots, cfg); err != nil {
			return CloseResult{}, err
		}
	}

	if _, err := r.execJSON(ctx, cfg,
		"close",
		"--no-focus",
		"--pane-id", req.Target,
	); err != nil {
		return CloseResult{}, err
	}
	_ = r.ledger.Remove(req.Target)

	return CloseResult{
		Target:  req.Target,
		Runtime: RuntimeTUI,
		Closed:  true,
	}, nil
}
