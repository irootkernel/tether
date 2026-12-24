package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"tether/internal/config"
	"tether/internal/domain"
)

// TUIRuntime implements Runtime against live `herdr 0.9.5+` (`TETHER_HERDR_BIN` seam) with `--no-focus`, multi-session discovery, project-cwd workspace/tab placement, and `(session, pane_id)` ownership isolation.
type TUIRuntime struct {
	ledger *Ledger
	getenv func(string) string
	runner CLIRunner
}

// NewTUIRuntime creates a herdr-tui 0.9.5+ adapter.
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

func formatHerdrStderr(stderr []byte, fallback error) string {
	trimmed := bytes.TrimSpace(stderr)
	if len(trimmed) > 0 {
		var apiErr struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(trimmed, &apiErr) == nil && apiErr.Error.Message != "" {
			if apiErr.Error.Code != "" {
				return fmt.Sprintf("%s: %s", apiErr.Error.Code, apiErr.Error.Message)
			}
			return apiErr.Error.Message
		}
		return string(trimmed)
	}
	if fallback != nil {
		return fallback.Error()
	}
	return "unknown error"
}

func (r *TUIRuntime) execSessionCmd(ctx context.Context, session string, subArgs ...string) ([]byte, error) {
	var args []string
	trimmedSess := strings.TrimSpace(session)
	if trimmedSess != "" && trimmedSess != DefaultSessionName {
		args = append(args, "--session", trimmedSess)
	}
	args = append(args, subArgs...)

	env := scrubbedRuntimeEnv(os.Environ())
	stdout, stderr, err := r.runner(ctx, r.binary(), args, env)
	if err != nil {
		label := strings.Join(subArgs, " ")
		if len(subArgs) >= 2 {
			label = subArgs[0] + " " + subArgs[1]
		} else if len(subArgs) == 1 {
			label = subArgs[0]
		}
		return nil, domain.NewError("HERDR_TUI_EXEC_FAILED", fmt.Sprintf("herdr %s failed: %s", label, formatHerdrStderr(stderr, err)))
	}
	return stdout, nil
}

type rawTUISessionEntry struct {
	Name    string `json:"name"`
	Default bool   `json:"default"`
	Running bool   `json:"running"`
}

func (r *TUIRuntime) discoverSessions(ctx context.Context) ([]rawTUISessionEntry, error) {
	env := scrubbedRuntimeEnv(os.Environ())
	stdout, stderr, err := r.runner(ctx, r.binary(), []string{"session", "list", "--json"}, env)
	if err != nil {
		return nil, domain.NewError("HERDR_TUI_EXEC_FAILED", fmt.Sprintf("herdr session list failed: %s", formatHerdrStderr(stderr, err)))
	}
	var parsed struct {
		Sessions []rawTUISessionEntry `json:"sessions"`
	}
	if err := json.Unmarshal(stdout, &parsed); err != nil {
		return nil, fmt.Errorf("decode herdr session list --json: %w", err)
	}
	var running []rawTUISessionEntry
	for _, s := range parsed.Sessions {
		if !s.Running {
			continue
		}
		if strings.TrimSpace(s.Name) == "" {
			s.Name = DefaultSessionName
		}
		running = append(running, s)
	}
	return running, nil
}

// DiscoverActiveSessions returns the names of currently running herdr-tui server sessions.
func (r *TUIRuntime) DiscoverActiveSessions(ctx context.Context, _ config.Config) ([]string, error) {
	running, err := r.discoverSessions(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(running))
	for _, s := range running {
		names = append(names, s.Name)
	}
	return names, nil
}

func (r *TUIRuntime) resolveTargetSession(ctx context.Context, requested string, cfg config.Config) (string, error) {
	if eff := firstNonEmpty(requested, cfg.TUISession); eff != "" {
		return normalizeTUISession(eff), nil
	}
	running, err := r.discoverSessions(ctx)
	if err != nil {
		return "", err
	}
	if len(running) == 0 {
		return "", domain.NewError("HERDR_UNAVAILABLE", "no running herdr-tui session found; start a herdr session or pass runtime=\"core\"")
	}
	if len(running) >= 2 {
		names := make([]string, 0, len(running))
		for _, s := range running {
			names = append(names, s.Name)
		}
		return "", domain.NewErrorWithDetails(
			"HERDR_SESSION_REQUIRED",
			fmt.Sprintf("multiple herdr-tui sessions are running (%s); specify session explicitly", strings.Join(names, ", ")),
			map[string]any{"runtime": RuntimeTUI, "sessions": names},
		)
	}
	return normalizeTUISession(running[0].Name), nil
}

type rawTUIPane struct {
	PaneID                string `json:"pane_id"`
	WorkspaceID           string `json:"workspace_id"`
	TabID                 string `json:"tab_id"`
	Label                 string `json:"label"`
	Title                 string `json:"title"`
	TerminalTitleStripped string `json:"terminal_title_stripped"`
	Name                  string `json:"name"`
	Agent                 string `json:"agent"`
	DisplayAgent          string `json:"display_agent"`
	CWD                   string `json:"cwd"`
	ForegroundCWD         string `json:"foreground_cwd"`
	AgentStatus           string `json:"agent_status"`
	OSC7501               string `json:"osc_7501"`
}

func (p rawTUIPane) displayName() string {
	return firstNonEmpty(p.Label, p.Title, p.TerminalTitleStripped, p.Name, p.DisplayAgent, p.Agent)
}

func (p rawTUIPane) status() string {
	return firstNonEmpty(p.OSC7501, p.AgentStatus)
}

func (p rawTUIPane) isAquariumAgentPane() bool {
	for _, s := range []string{p.Label, p.Title, p.Name, p.Agent, p.DisplayAgent} {
		if strings.HasPrefix(strings.TrimSpace(s), "aq:") {
			return true
		}
	}
	return false
}

type rawTUIWorkspace struct {
	WorkspaceID string `json:"workspace_id"`
	Label       string `json:"label"`
	Worktree    *struct {
		Path string `json:"path"`
	} `json:"worktree"`
}

func decodeTUIPaneList(stdout []byte) ([]rawTUIPane, error) {
	var apiResp struct {
		Result struct {
			Panes []rawTUIPane `json:"panes"`
		} `json:"result"`
		Panes []rawTUIPane `json:"panes"`
	}
	if err := json.Unmarshal(stdout, &apiResp); err == nil {
		if apiResp.Result.Panes != nil {
			return apiResp.Result.Panes, nil
		}
		if apiResp.Panes != nil {
			return apiResp.Panes, nil
		}
	}
	var arr []rawTUIPane
	if err := json.Unmarshal(stdout, &arr); err != nil {
		return nil, fmt.Errorf("decode herdr pane list json: %w", err)
	}
	return arr, nil
}

func decodeTUIWorkspaceList(stdout []byte) ([]rawTUIWorkspace, error) {
	var apiResp struct {
		Result struct {
			Workspaces []rawTUIWorkspace `json:"workspaces"`
		} `json:"result"`
		Workspaces []rawTUIWorkspace `json:"workspaces"`
	}
	if err := json.Unmarshal(stdout, &apiResp); err != nil {
		return nil, fmt.Errorf("decode herdr workspace list json: %w", err)
	}
	if apiResp.Result.Workspaces != nil {
		return apiResp.Result.Workspaces, nil
	}
	return apiResp.Workspaces, nil
}

func (r *TUIRuntime) listSingleSession(ctx context.Context, session string, ownedSet map[string]OwnedPaneEntry, roots []string) ([]rawTUIPane, []PaneInfo, error) {
	normSess := normalizeTUISession(session)
	stdout, err := r.execSessionCmd(ctx, normSess, "pane", "list")
	if err != nil {
		return nil, nil, err
	}
	rawPanes, err := decodeTUIPaneList(stdout)
	if err != nil {
		return nil, nil, err
	}

	var visible []PaneInfo
	for _, p := range rawPanes {
		if p.PaneID == "" {
			continue
		}
		_, owned := ownedSet[LedgerKey(normSess, p.PaneID)]
		inWorkspace := pathWithinRoots(p.CWD, roots) || pathWithinRoots(p.ForegroundCWD, roots)
		isAgent := p.isAquariumAgentPane()
		if !owned && !inWorkspace && !isAgent {
			continue
		}
		visible = append(visible, PaneInfo{
			Target:        p.PaneID,
			Runtime:       RuntimeTUI,
			Session:       normSess,
			WorkspaceID:   p.WorkspaceID,
			TabID:         p.TabID,
			Name:          p.displayName(),
			CWD:           p.CWD,
			ForegroundCWD: p.ForegroundCWD,
			OSC7501:       p.status(),
			OwnedByTether: owned,
		})
	}
	return rawPanes, visible, nil
}

// List enumerates workspace-scoped or tether-owned panes for a targeted session or across all running herdr-tui sessions.
func (r *TUIRuntime) List(ctx context.Context, session string, roots []string, cfg config.Config) ([]SessionInfo, []PaneInfo, error) {
	ownedSet, err := r.ledger.Snapshot()
	if err != nil {
		return nil, nil, err
	}

	targetSess := firstNonEmpty(session, cfg.TUISession)
	if targetSess != "" {
		normSess := normalizeTUISession(targetSess)
		_, visible, err := r.listSingleSession(ctx, normSess, ownedSet, roots)
		if err != nil {
			return nil, nil, err
		}
		sessions := []SessionInfo{{
			Runtime:   RuntimeTUI,
			Session:   normSess,
			Default:   normSess == DefaultSessionName,
			Reachable: true,
			PaneCount: len(visible),
		}}
		return sessions, visible, nil
	}

	running, err := r.discoverSessions(ctx)
	if err != nil {
		return nil, nil, err
	}
	sessions := make([]SessionInfo, 0, len(running))
	var allVisible []PaneInfo
	for _, s := range running {
		normSess := normalizeTUISession(s.Name)
		_, visible, listErr := r.listSingleSession(ctx, normSess, ownedSet, roots)
		if listErr != nil {
			sessions = append(sessions, SessionInfo{
				Runtime:   RuntimeTUI,
				Session:   normSess,
				Default:   s.Default,
				Reachable: false,
				Error:     listErr.Error(),
			})
			continue
		}
		sessions = append(sessions, SessionInfo{
			Runtime:   RuntimeTUI,
			Session:   normSess,
			Default:   s.Default,
			Reachable: true,
			PaneCount: len(visible),
		})
		allVisible = append(allVisible, visible...)
	}
	return sessions, allVisible, nil
}

func (r *TUIRuntime) findMatchingWorkspaceID(ctx context.Context, session, workspaceDir string) (string, error) {
	targetCWD := canonicalOrCleanPath(workspaceDir)
	stdout, err := r.execSessionCmd(ctx, session, "pane", "list")
	if err != nil {
		return "", err
	}
	rawPanes, err := decodeTUIPaneList(stdout)
	if err != nil {
		return "", err
	}
	for _, p := range rawPanes {
		if p.WorkspaceID == "" {
			continue
		}
		if (p.CWD != "" && canonicalOrCleanPath(p.CWD) == targetCWD) ||
			(p.ForegroundCWD != "" && canonicalOrCleanPath(p.ForegroundCWD) == targetCWD) {
			return p.WorkspaceID, nil
		}
	}

	if wsOut, wsErr := r.execSessionCmd(ctx, session, "workspace", "list"); wsErr == nil {
		if workspaces, decErr := decodeTUIWorkspaceList(wsOut); decErr == nil {
			for _, w := range workspaces {
				if w.WorkspaceID != "" && w.Worktree != nil && w.Worktree.Path != "" && canonicalOrCleanPath(w.Worktree.Path) == targetCWD {
					return w.WorkspaceID, nil
				}
			}
		}
	}
	return "", nil
}

// Open spawns a non-focused tab in an existing matching-cwd workspace (`tab create --no-focus`) or creates a dedicated project workspace (`workspace create --no-focus`), recording `(session, pane_id)` ownership.
func (r *TUIRuntime) Open(ctx context.Context, req OpenRequest, _ []string, cfg config.Config) (PaneInfo, error) {
	session, err := r.resolveTargetSession(ctx, req.Session, cfg)
	if err != nil {
		return PaneInfo{}, err
	}

	wsID := strings.TrimSpace(req.WorkspaceID)
	if wsID == "" {
		matchedWS, matchErr := r.findMatchingWorkspaceID(ctx, session, req.WorkspaceDir)
		if matchErr != nil {
			return PaneInfo{}, matchErr
		}
		wsID = matchedWS
	}

	var argv []string
	if wsID != "" {
		argv = []string{"tab", "create", "--workspace", wsID, "--cwd", req.WorkspaceDir}
		if name := strings.TrimSpace(req.Name); name != "" {
			argv = append(argv, "--label", name)
		}
		argv = append(argv, "--no-focus")
	} else {
		label := strings.TrimSpace(req.Name)
		if label == "" {
			label = filepath.Base(req.WorkspaceDir)
		}
		argv = []string{"workspace", "create", "--cwd", req.WorkspaceDir, "--label", label, "--no-focus"}
	}

	stdout, err := r.execSessionCmd(ctx, session, argv...)
	if err != nil {
		return PaneInfo{}, err
	}

	var created struct {
		Result struct {
			Workspace rawTUIWorkspace `json:"workspace"`
			Tab       struct {
				TabID       string `json:"tab_id"`
				WorkspaceID string `json:"workspace_id"`
				Label       string `json:"label"`
			} `json:"tab"`
			RootPane rawTUIPane `json:"root_pane"`
		} `json:"result"`
		PaneID      string `json:"pane_id"`
		WorkspaceID string `json:"workspace_id"`
		TabID       string `json:"tab_id"`
	}
	if err := json.Unmarshal(stdout, &created); err != nil {
		return PaneInfo{}, domain.NewError("HERDR_TUI_PROTOCOL_ERROR", fmt.Sprintf("herdr %s returned invalid json: %v", argv[0], err))
	}

	paneID := firstNonEmpty(created.Result.RootPane.PaneID, created.PaneID)
	if paneID == "" {
		return PaneInfo{}, domain.NewError("HERDR_TUI_PROTOCOL_ERROR", fmt.Sprintf("herdr %s did not return a valid root_pane.pane_id", argv[0]))
	}
	outWSID := firstNonEmpty(created.Result.RootPane.WorkspaceID, created.Result.Tab.WorkspaceID, created.Result.Workspace.WorkspaceID, created.WorkspaceID, wsID)
	outTabID := firstNonEmpty(created.Result.RootPane.TabID, created.Result.Tab.TabID, created.TabID)
	outName := firstNonEmpty(created.Result.RootPane.displayName(), created.Result.Tab.Label, strings.TrimSpace(req.Name), filepath.Base(req.WorkspaceDir))
	outStatus := firstNonEmpty(created.Result.RootPane.status(), "idle")

	if err := r.ledger.Record(session, paneID, req.WorkspaceDir); err != nil {
		return PaneInfo{}, err
	}

	if cmdText := strings.TrimSpace(req.Command); cmdText != "" {
		if _, err := r.execSessionCmd(ctx, session, "pane", "run", paneID, "--", cmdText); err != nil {
			return PaneInfo{}, err
		}
	}

	return PaneInfo{
		Target:        paneID,
		Runtime:       RuntimeTUI,
		Session:       session,
		WorkspaceID:   outWSID,
		TabID:         outTabID,
		Name:          outName,
		CWD:           req.WorkspaceDir,
		ForegroundCWD: created.Result.RootPane.ForegroundCWD,
		OSC7501:       outStatus,
		OwnedByTether: true,
	}, nil
}

func (r *TUIRuntime) verifyVisiblePane(ctx context.Context, session, target string, roots []string) (PaneInfo, error) {
	ownedSet, err := r.ledger.Snapshot()
	if err != nil {
		return PaneInfo{}, err
	}
	_, visible, err := r.listSingleSession(ctx, session, ownedSet, roots)
	if err != nil {
		return PaneInfo{}, err
	}
	for _, p := range visible {
		if p.Target == target {
			return p, nil
		}
	}
	return PaneInfo{}, domain.NewError("HERDR_PANE_NOT_FOUND", fmt.Sprintf("herdr-tui pane %q was not found in session %q inside configured workspace_roots", target, session))
}

func splitScrollbackText(text string) []string {
	cleaned := strings.ReplaceAll(text, "\r\n", "\n")
	cleaned = strings.TrimSuffix(cleaned, "\n")
	if cleaned == "" {
		return []string{}
	}
	return strings.Split(cleaned, "\n")
}

// Read returns bounded unwrapped scrollback from a workspace-scoped or tether-owned herdr-tui pane (fast-pathing ledger-owned panes in 1 subprocess when session is resolved).
func (r *TUIRuntime) Read(ctx context.Context, req ReadRequest, roots []string, cfg config.Config) (ReadResult, error) {
	session, err := r.resolveTargetSession(ctx, req.Session, cfg)
	if err != nil {
		return ReadResult{}, err
	}

	var oscStatus string
	if entry, owned, err := r.ledger.Lookup(session, req.Target); err != nil {
		return ReadResult{}, err
	} else if !owned || !pathWithinRoots(entry.Workspace, roots) {
		pane, visErr := r.verifyVisiblePane(ctx, session, req.Target, roots)
		if visErr != nil {
			return ReadResult{}, visErr
		}
		oscStatus = pane.OSC7501
	}

	lines := clampReadLines(req.Lines, cfg)
	stdout, err := r.execSessionCmd(ctx, session,
		"pane", "read",
		"--source", "recent-unwrapped",
		"--lines", strconv.Itoa(lines),
		req.Target,
	)
	if err != nil {
		return ReadResult{}, err
	}

	var parsed struct {
		Result struct {
			Read struct {
				Text string `json:"text"`
			} `json:"read"`
		} `json:"result"`
		OSC7501 string   `json:"osc_7501"`
		Lines   []string `json:"lines"`
		Text    string   `json:"text"`
	}
	var outLines []string
	var outText string
	if err := json.Unmarshal(stdout, &parsed); err == nil && (parsed.Result.Read.Text != "" || parsed.Text != "" || parsed.Lines != nil || bytes.HasPrefix(bytes.TrimSpace(stdout), []byte("{"))) {
		if parsed.OSC7501 != "" {
			oscStatus = parsed.OSC7501
		}
		switch {
		case parsed.Lines != nil:
			outLines = parsed.Lines
			outText = parsed.Text
			if outText == "" && len(outLines) > 0 {
				outText = strings.Join(outLines, "\n")
			}
		case parsed.Result.Read.Text != "":
			outLines = splitScrollbackText(parsed.Result.Read.Text)
			outText = strings.Join(outLines, "\n")
		default:
			outLines = splitScrollbackText(parsed.Text)
			outText = strings.Join(outLines, "\n")
		}
	} else {
		outLines = splitScrollbackText(string(stdout))
		outText = strings.Join(outLines, "\n")
	}
	if len(outLines) > lines {
		outLines = outLines[len(outLines)-lines:]
		outText = strings.Join(outLines, "\n")
	}

	return ReadResult{
		Target:  req.Target,
		Runtime: RuntimeTUI,
		Session: session,
		OSC7501: oscStatus,
		Lines:   outLines,
		Text:    outText,
	}, nil
}

// Send writes single-line commands via `pane run` (1-subprocess fast-path when owned) or multiline prompts via bracketed-paste `pane send-text` + `pane send-keys enter`.
func (r *TUIRuntime) Send(ctx context.Context, req SendRequest, roots []string, cfg config.Config) (SendResult, error) {
	session, err := r.resolveTargetSession(ctx, req.Session, cfg)
	if err != nil {
		return SendResult{}, err
	}

	entry, owned, err := r.ledger.Lookup(session, req.Target)
	if err != nil {
		return SendResult{}, err
	}
	if !owned && !req.AllowExternal {
		return SendResult{}, domain.NewError("HERDR_NOT_OWNED", fmt.Sprintf("herdr-tui pane %q in session %q is not owned by tether; pass allow_external=true to authorize mutating a non-owned pane", req.Target, session))
	}
	if !owned || !pathWithinRoots(entry.Workspace, roots) {
		pane, visErr := r.verifyVisiblePane(ctx, session, req.Target, roots)
		if visErr != nil {
			return SendResult{}, visErr
		}
		if isBlockedOSCStatus(pane.OSC7501) && !req.AllowExternal {
			return SendResult{}, domain.NewError("HERDR_PANE_BLOCKED", fmt.Sprintf("herdr-tui pane %q in session %q is blocked (%s); inspect via herdr_read and confirm with Master", req.Target, session, pane.OSC7501))
		}
	}

	if strings.ContainsAny(req.Input, "\r\n") {
		normalized := strings.TrimRight(strings.ReplaceAll(req.Input, "\r\n", "\n"), "\n")
		pastePayload := normalized
		if !strings.HasPrefix(pastePayload, "\x1b[200~") {
			pastePayload = "\x1b[200~" + normalized + "\x1b[201~"
		}
		if _, err := r.execSessionCmd(ctx, session, "pane", "send-text", req.Target, "--", pastePayload); err != nil {
			return SendResult{}, err
		}
		if _, err := r.execSessionCmd(ctx, session, "pane", "send-keys", req.Target, "enter"); err != nil {
			return SendResult{}, err
		}
	} else {
		if _, err := r.execSessionCmd(ctx, session, "pane", "run", req.Target, "--", req.Input); err != nil {
			return SendResult{}, err
		}
	}

	res := SendResult{
		Target:  req.Target,
		Runtime: RuntimeTUI,
		Session: session,
		Sent:    true,
	}
	if req.Wait {
		sb, readErr := r.Read(ctx, ReadRequest{Session: session, Target: req.Target, Lines: clampReadLines(0, cfg)}, roots, cfg)
		if readErr == nil {
			res.Scrollback = &sb
		}
	}
	return res, nil
}

// Close closes a tether-owned (or allow_external: true) herdr-tui pane via `pane close <pane_id>` (1-subprocess fast-path when owned).
func (r *TUIRuntime) Close(ctx context.Context, req CloseRequest, roots []string, cfg config.Config) (CloseResult, error) {
	session, err := r.resolveTargetSession(ctx, req.Session, cfg)
	if err != nil {
		return CloseResult{}, err
	}

	entry, owned, err := r.ledger.Lookup(session, req.Target)
	if err != nil {
		return CloseResult{}, err
	}
	if !owned && !req.AllowExternal {
		return CloseResult{}, domain.NewError("HERDR_NOT_OWNED", fmt.Sprintf("herdr-tui pane %q in session %q is not owned by tether; pass allow_external=true to authorize closing a non-owned pane", req.Target, session))
	}
	if !owned || !pathWithinRoots(entry.Workspace, roots) {
		if _, err := r.verifyVisiblePane(ctx, session, req.Target, roots); err != nil {
			return CloseResult{}, err
		}
	}

	if _, err := r.execSessionCmd(ctx, session, "pane", "close", req.Target); err != nil {
		return CloseResult{}, err
	}
	_ = r.ledger.Remove(session, req.Target)

	return CloseResult{
		Target:  req.Target,
		Runtime: RuntimeTUI,
		Session: session,
		Closed:  true,
	}, nil
}
