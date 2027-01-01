package herdr

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/domain"
)

const (
	maxHerdrAppRenameAttempts   = 5
	herdrAppRenameRetryInterval = 100 * time.Millisecond
	herdrAppAdoptTimeout        = 500 * time.Millisecond
)

// CoreRuntime implements Runtime against `herdr-core` (`hc 0.1.20+`, `TETHER_HC_BIN` seam, Herdr Desktop `Herdr.app`) using `--label owner=tether` isolation and `HC_SESSION` routing.
type CoreRuntime struct {
	getenv   func(string) string
	runner   CLIRunner
	probe    CoreProbeFunc
	airlock  AirlockChecker
	wait     func(context.Context, time.Duration) error
	newTabID func(existing map[string]struct{}) string
}

// NewCoreRuntime creates a non-starting herdr-core (`hc`) adapter.
func NewCoreRuntime(getenv func(string) string, runner CLIRunner) *CoreRuntime {
	if getenv == nil {
		getenv = os.Getenv
	}
	if runner == nil {
		runner = defaultCLIRunner
	}
	return &CoreRuntime{
		getenv:   getenv,
		runner:   runner,
		probe:    ProbeCoreReadiness,
		airlock:  CheckAirlockTakeoverLock,
		wait:     defaultWait,
		newTabID: defaultTabIDGenerator,
	}
}

// SetCoreProbe overrides the non-starting AF_UNIX readiness probe (intended for unit/integration tests).
func (r *CoreRuntime) SetCoreProbe(fn CoreProbeFunc) {
	if fn != nil {
		r.probe = fn
	}
}

// SetAirlockChecker overrides the optional read-only airlock.sock takeover checker (intended for tests).
func (r *CoreRuntime) SetAirlockChecker(fn AirlockChecker) {
	if fn != nil {
		r.airlock = fn
	}
}

// SetWaitFunc overrides the bounded retry wait function used during Herdr.app pane adoption (intended for tests).
func (r *CoreRuntime) SetWaitFunc(fn func(context.Context, time.Duration) error) {
	if fn != nil {
		r.wait = fn
	}
}

// SetTabIDGenerator overrides collision-free Herdr.app tab ID generation (intended for deterministic tests).
func (r *CoreRuntime) SetTabIDGenerator(fn func(existing map[string]struct{}) string) {
	if fn != nil {
		r.newTabID = fn
	}
}

func defaultWait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func defaultTabIDGenerator(existing map[string]struct{}) string {
	var buf [3]byte
	for i := 0; i < 16; i++ {
		if _, err := rand.Read(buf[:]); err == nil {
			cand := "tb-c-" + hex.EncodeToString(buf[:])
			if _, taken := existing[cand]; !taken {
				return cand
			}
		}
	}
	for n := 1; ; n++ {
		cand := fmt.Sprintf("tb-c-%d", n)
		if _, taken := existing[cand]; !taken {
			return cand
		}
	}
}

func (r *CoreRuntime) Name() string { return RuntimeCore }

func (r *CoreRuntime) binary() string {
	if b := strings.TrimSpace(r.getenv("TETHER_HC_BIN")); b != "" {
		return b
	}
	return "hc"
}

func (r *CoreRuntime) herdrAppBinary() (string, bool) {
	b := strings.TrimSpace(r.getenv("TETHER_HERDR_APP_BIN"))
	switch strings.ToLower(b) {
	case "none", "off", "disabled":
		return "", false
	case "":
		return "herdr-app", true
	default:
		return b, true
	}
}

func (r *CoreRuntime) effectiveSessionName(requested string) string {
	return firstNonEmpty(requested, r.getenv("HC_SESSION"), DefaultSessionName)
}

func (r *CoreRuntime) runtimeEnv(session string) []string {
	var extra []string
	if eff := firstNonEmpty(session, r.getenv("HC_SESSION")); eff != "" {
		extra = append(extra, "HC_SESSION="+eff)
	}
	if sock := strings.TrimSpace(r.getenv("HC_SOCKET")); sock != "" {
		extra = append(extra, "HC_SOCKET="+sock)
	}
	return scrubbedRuntimeEnv(os.Environ(), extra...)
}

func (r *CoreRuntime) ensureReady(ctx context.Context, session string) (CoreProbeResult, error) {
	effSess := r.effectiveSessionName(session)
	res := r.probe(ctx, session, r.getenv)
	if !res.Reachable {
		msg := res.Error
		if msg == "" {
			msg = "socket unavailable"
		}
		return res, domain.NewError("HERDR_CORE_UNAVAILABLE", fmt.Sprintf("herdr-core session %q is unavailable: %s", effSess, msg))
	}
	return res, nil
}

func (r *CoreRuntime) execHC(ctx context.Context, session string, subArgs ...string) ([]byte, error) {
	if len(subArgs) > 0 && subArgs[0] == "server" {
		return nil, domain.NewError("HERDR_CORE_FORBIDDEN_ACTION", "tether never starts or stops the herdr-core server")
	}

	env := r.runtimeEnv(session)
	stdout, stderr, err := r.runner(ctx, r.binary(), subArgs, env)
	if err != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = err.Error()
		}
		verb := ""
		if len(subArgs) > 0 {
			verb = subArgs[0]
		}
		return nil, domain.NewError("HERDR_CORE_EXEC_FAILED", fmt.Sprintf("hc %s failed: %s", verb, msg))
	}
	return stdout, nil
}

func (r *CoreRuntime) execHerdrApp(ctx context.Context, session, appBin string, subArgs ...string) ([]byte, []byte, error) {
	return r.runner(ctx, appBin, subArgs, r.runtimeEnv(session))
}

type herdrAppState struct {
	Spaces []struct {
		ID     string `json:"id"`
		Folder string `json:"folder"`
		Tabs   []struct {
			ID        string `json:"id"`
			Terminals []struct {
				Terminal string `json:"terminal"`
				Pane     string `json:"pane"`
			} `json:"terminals"`
		} `json:"tabs"`
	} `json:"spaces"`
}

func findEnclosingGitRoot(dir string, roots []string) string {
	cur := canonicalOrCleanPath(dir)
	if cur == "" {
		return ""
	}
	for {
		if len(roots) > 0 && !config.IsWithinRoots(cur, roots) {
			return ""
		}
		if _, err := os.Lstat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func (r *CoreRuntime) resolveSpaceAndTab(ctx context.Context, session, appBin, workspaceDir string, roots []string) (spaceID, tabID string) {
	stdout, _, err := r.execHerdrApp(ctx, session, appBin, "ls")
	if err != nil {
		return "", ""
	}
	var st herdrAppState
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &st); err != nil {
		return "", ""
	}

	targetDir := canonicalOrCleanPath(workspaceDir)
	repoRoot := findEnclosingGitRoot(targetDir, roots)
	existingTabs := make(map[string]struct{})
	var repoMatchID string

	for _, sp := range st.Spaces {
		for _, tb := range sp.Tabs {
			if tb.ID != "" {
				existingTabs[tb.ID] = struct{}{}
			}
		}
		id := strings.TrimSpace(sp.ID)
		if id == "" || strings.HasPrefix(id, "-") {
			continue
		}
		spDir := canonicalOrCleanPath(sp.Folder)
		if spDir == "" {
			continue
		}
		if config.SamePath(spDir, targetDir) {
			spaceID = id
			break
		}
		if repoRoot != "" && config.SamePath(spDir, repoRoot) && repoMatchID == "" {
			repoMatchID = id
		}
	}

	if spaceID == "" {
		spaceID = repoMatchID
	}
	if spaceID == "" {
		return "", ""
	}
	// Finish collecting tab IDs if exact match broke out early.
	for _, sp := range st.Spaces {
		for _, tb := range sp.Tabs {
			if tb.ID != "" {
				existingTabs[tb.ID] = struct{}{}
			}
		}
	}
	tabID = r.newTabID(existingTabs)
	return spaceID, tabID
}

func findAdoptedPaneID(st herdrAppState, terminalAddr, tabID string) string {
	var fallback string
	for _, sp := range st.Spaces {
		for _, tb := range sp.Tabs {
			for _, term := range tb.Terminals {
				if term.Terminal == terminalAddr && strings.TrimSpace(term.Pane) != "" {
					if tabID == "" || tb.ID == tabID {
						return strings.TrimSpace(term.Pane)
					}
					if fallback == "" {
						fallback = strings.TrimSpace(term.Pane)
					}
				}
			}
		}
	}
	return fallback
}

func (r *CoreRuntime) renameAdoptedTabAndPane(ctx context.Context, session, appBin, tabID, terminalAddr, displayName string) {
	if tabID == "" || terminalAddr == "" || displayName == "" {
		return
	}
	adoptCtx, cancel := context.WithTimeout(ctx, herdrAppAdoptTimeout)
	defer cancel()

	var paneID string
	for attempt := 0; attempt < maxHerdrAppRenameAttempts; attempt++ {
		if adoptCtx.Err() != nil {
			return
		}
		stdout, _, err := r.execHerdrApp(adoptCtx, session, appBin, "ls")
		if err == nil {
			var st herdrAppState
			if json.Unmarshal(bytes.TrimSpace(stdout), &st) == nil {
				if p := findAdoptedPaneID(st, terminalAddr, tabID); p != "" {
					paneID = p
					break
				}
			}
		}
		if attempt < maxHerdrAppRenameAttempts-1 {
			if err := r.wait(adoptCtx, herdrAppRenameRetryInterval); err != nil {
				return
			}
		}
	}
	if paneID == "" || adoptCtx.Err() != nil {
		return
	}
	_, _, _ = r.execHerdrApp(adoptCtx, session, appBin, "do", "tab.rename", "--id", tabID, "--name", displayName)
	if adoptCtx.Err() != nil {
		return
	}
	_, _, _ = r.execHerdrApp(adoptCtx, session, appBin, "do", "pane.rename", "--pane", paneID, "--name", displayName)
}

type rawHCStatus struct {
	State string `json:"state"`
	Kind  string `json:"kind,omitempty"`
	Msg   string `json:"msg,omitempty"`
}

type rawHCTerminal struct {
	Address   string            `json:"address"`
	Terminal  string            `json:"terminal"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	State     string            `json:"state"`
	CWD       string            `json:"cwd"`
	Labels    map[string]string `json:"labels"`
	OSC7501   string            `json:"osc_7501"`
	OSC7501B  string            `json:"osc7501"`
	RawStatus json.RawMessage   `json:"status"`
}

func (t rawHCTerminal) targetID() string {
	return firstNonEmpty(t.Address, t.Terminal, t.ID)
}

func (t rawHCTerminal) oscStatus() string {
	if t.OSC7501 != "" {
		return t.OSC7501
	}
	if t.OSC7501B != "" {
		return t.OSC7501B
	}
	trimmed := bytes.TrimSpace(t.RawStatus)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			return s
		}
	}
	var st rawHCStatus
	if json.Unmarshal(trimmed, &st) == nil && st.State != "" {
		if st.Kind != "" {
			return st.State + ":" + st.Kind
		}
		return st.State
	}
	return ""
}

func (t rawHCTerminal) isOwnedByTether() bool {
	return t.Labels != nil && t.Labels["owner"] == "tether"
}

func (t rawHCTerminal) isAquariumAgentPane() bool {
	if t.Labels == nil {
		return false
	}
	return t.Labels["subagent_pane"] == "1" || t.Labels["owner"] == "tether"
}

func decodeHCTerminals(stdout []byte) ([]rawHCTerminal, error) {
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var list []rawHCTerminal
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, fmt.Errorf("decode hc ls --json array: %w", err)
		}
		return list, nil
	}
	var envelope struct {
		Terminals []rawHCTerminal `json:"terminals"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, fmt.Errorf("decode hc ls --json: %w", err)
	}
	return envelope.Terminals, nil
}

// DiscoverActiveSessions probes whether the default (or configured HC_SESSION) herdr-core session is currently reachable.
func (r *CoreRuntime) DiscoverActiveSessions(ctx context.Context, _ config.Config) ([]string, error) {
	if _, err := r.ensureReady(ctx, ""); err != nil {
		return nil, err
	}
	sess := r.effectiveSessionName("")
	if _, err := r.execHC(ctx, "", "ls", "--json"); err != nil {
		return nil, err
	}
	return []string{sess}, nil
}

// List returns live hc terminals inside workspace_roots or carrying explicit `subagent_pane=1` / `owner=tether` labels via `hc ls --json`.
func (r *CoreRuntime) List(ctx context.Context, session string, roots []string, _ config.Config) ([]SessionInfo, []PaneInfo, error) {
	if _, err := r.ensureReady(ctx, session); err != nil {
		return nil, nil, err
	}
	effSess := r.effectiveSessionName(session)
	stdout, err := r.execHC(ctx, session, "ls", "--json")
	if err != nil {
		return nil, nil, err
	}

	terminals, err := decodeHCTerminals(stdout)
	if err != nil {
		return nil, nil, err
	}

	var visible []PaneInfo
	for _, term := range terminals {
		id := term.targetID()
		if id == "" || strings.EqualFold(term.State, "finished") {
			continue
		}
		owned := term.isOwnedByTether()
		inWS := pathWithinRoots(term.CWD, roots)
		agent := term.isAquariumAgentPane()
		if !owned && !inWS && !agent {
			continue
		}
		visible = append(visible, PaneInfo{
			Target:        id,
			Runtime:       RuntimeCore,
			Session:       effSess,
			Name:          term.Name,
			CWD:           term.CWD,
			OSC7501:       term.oscStatus(),
			Labels:        term.Labels,
			OwnedByTether: owned,
		})
	}

	sessions := []SessionInfo{{
		Runtime:   RuntimeCore,
		Session:   effSess,
		Default:   effSess == DefaultSessionName,
		Reachable: true,
		PaneCount: len(visible),
	}}
	return sessions, visible, nil
}

// Open launches a background hc terminal via `hc run --bg --json --no-parent --no-notify --label subagent_pane=1 --label owner=tether --cwd <dir> [--name <slug>] [-- /bin/zsh -lc <cmd>]`.
// When targeting the "default" session and Herdr.app is available, it adopts the terminal into the matching Space/Tab without stealing focus and renames it to "[C] <role>-<id>".
func (r *CoreRuntime) Open(ctx context.Context, req OpenRequest, roots []string, _ config.Config) (PaneInfo, error) {
	coreSlug, displayName, err := NormalizeCoreNames(req.Name)
	if err != nil {
		return PaneInfo{}, err
	}
	if _, err := r.ensureReady(ctx, req.Session); err != nil {
		return PaneInfo{}, err
	}
	effSess := r.effectiveSessionName(req.Session)

	var appBin, spaceID, tabID string
	var appEnabled bool
	if effSess == DefaultSessionName {
		appBin, appEnabled = r.herdrAppBinary()
		if appEnabled {
			spaceID, tabID = r.resolveSpaceAndTab(ctx, req.Session, appBin, req.WorkspaceDir, roots)
		}
	}

	argv := []string{
		"run",
		"--bg",
		"--json",
		"--no-parent",
		"--no-notify",
		"--label", "subagent_pane=1",
		"--label", "owner=tether",
	}
	if spaceID != "" && tabID != "" {
		argv = append(argv, "--label", "herdr.space="+spaceID, "--label", "herdr.tab="+tabID)
	}
	argv = append(argv, "--cwd", req.WorkspaceDir)
	if coreSlug != "" {
		argv = append(argv, "--name", coreSlug)
	}
	if cmdText := strings.TrimSpace(req.Command); cmdText != "" {
		argv = append(append(argv, "--"), buildCoreShellArgv(cmdText)...)
	}

	stdout, err := r.execHC(ctx, req.Session, argv...)
	if err != nil {
		return PaneInfo{}, err
	}

	var created rawHCTerminal
	if err := json.Unmarshal(stdout, &created); err != nil || created.targetID() == "" {
		return PaneInfo{}, domain.NewError("HERDR_CORE_PROTOCOL_ERROR", "hc run did not return a valid terminal address/id")
	}

	if spaceID != "" && tabID != "" && displayName != "" {
		r.renameAdoptedTabAndPane(ctx, req.Session, appBin, tabID, created.targetID(), displayName)
	}

	labels := created.Labels
	if len(labels) == 0 {
		labels = map[string]string{
			"subagent_pane": "1",
			"owner":         "tether",
		}
		if spaceID != "" && tabID != "" {
			labels["herdr.space"] = spaceID
			labels["herdr.tab"] = tabID
		}
	}
	return PaneInfo{
		Target:        created.targetID(),
		Runtime:       RuntimeCore,
		Session:       effSess,
		Name:          firstNonEmpty(created.Name, coreSlug),
		DisplayName:   displayName,
		CWD:           req.WorkspaceDir,
		OSC7501:       created.oscStatus(),
		Labels:        labels,
		OwnedByTether: true,
	}, nil
}

func (r *CoreRuntime) inspectVisibleTerminal(ctx context.Context, session, target string, roots []string) (PaneInfo, error) {
	effSess := r.effectiveSessionName(session)
	stdout, err := r.execHC(ctx, session, "get", "--json", target)
	if err != nil {
		return PaneInfo{}, domain.NewError("HERDR_PANE_NOT_FOUND", fmt.Sprintf("herdr-core terminal %q was not found in session %q", target, effSess))
	}

	var term rawHCTerminal
	if err := json.Unmarshal(stdout, &term); err != nil {
		return PaneInfo{}, fmt.Errorf("decode hc get --json: %w", err)
	}
	id := firstNonEmpty(term.targetID(), target)
	owned := term.isOwnedByTether()
	inWS := pathWithinRoots(term.CWD, roots)
	agent := term.isAquariumAgentPane()
	if !owned && !inWS && !agent {
		return PaneInfo{}, domain.NewError("HERDR_PANE_NOT_FOUND", fmt.Sprintf("herdr-core terminal %q was not found in scoped workspace/agent view", target))
	}
	return PaneInfo{
		Target:        id,
		Runtime:       RuntimeCore,
		Session:       effSess,
		Name:          term.Name,
		CWD:           term.CWD,
		OSC7501:       term.oscStatus(),
		Labels:        term.Labels,
		OwnedByTether: owned,
	}, nil
}

func splitScrollbackText(text string) []string {
	cleaned := strings.ReplaceAll(text, "\r\n", "\n")
	cleaned = strings.TrimSuffix(cleaned, "\n")
	if cleaned == "" {
		return []string{}
	}
	return strings.Split(cleaned, "\n")
}

// Read returns bounded unwrapped scrollback and OSC 7501 status via `hc read --json --lines <n> <terminal>`.
func (r *CoreRuntime) Read(ctx context.Context, req ReadRequest, roots []string, cfg config.Config) (ReadResult, error) {
	if _, err := r.ensureReady(ctx, req.Session); err != nil {
		return ReadResult{}, err
	}
	term, err := r.inspectVisibleTerminal(ctx, req.Session, req.Target, roots)
	if err != nil {
		return ReadResult{}, err
	}

	lines := clampReadLines(req.Lines, cfg)
	stdout, err := r.execHC(ctx, req.Session,
		"read",
		"--json",
		"--lines", strconv.Itoa(lines),
		term.Target,
	)
	if err != nil {
		return ReadResult{}, err
	}

	var parsed struct {
		OSC7501   string          `json:"osc_7501"`
		OSC7501B  string          `json:"osc7501"`
		RawStatus json.RawMessage `json:"status"`
		Lines     []string        `json:"lines"`
		Text      string          `json:"text"`
		Screen    string          `json:"screen"`
		Output    string          `json:"output"`
	}

	var outLines []string
	var outText string
	osc := term.OSC7501

	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) > 0 && trimmed[0] == '{' && json.Unmarshal(trimmed, &parsed) == nil {
		statusCarrier := rawHCTerminal{OSC7501: parsed.OSC7501, OSC7501B: parsed.OSC7501B, RawStatus: parsed.RawStatus}
		if s := statusCarrier.oscStatus(); s != "" {
			osc = s
		}
		switch {
		case parsed.Lines != nil:
			outLines = parsed.Lines
			outText = parsed.Text
			if outText == "" && len(outLines) > 0 {
				outText = strings.Join(outLines, "\n")
			}
		default:
			rawBody := firstNonEmpty(parsed.Text, parsed.Output, parsed.Screen)
			outLines = splitScrollbackText(rawBody)
			outText = strings.Join(outLines, "\n")
		}
	} else if len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			outLines = splitScrollbackText(s)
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
		Target:  term.Target,
		Runtime: RuntimeCore,
		Session: term.Session,
		OSC7501: osc,
		Lines:   outLines,
		Text:    outText,
	}, nil
}

// Send writes input to an `owner=tether` (or allow_external: true) hc terminal via `hc send --json [--wait --timeout 25] <terminal> -- <input>`, never passing `--force`.
func (r *CoreRuntime) Send(ctx context.Context, req SendRequest, roots []string, cfg config.Config) (SendResult, error) {
	if _, err := r.ensureReady(ctx, req.Session); err != nil {
		return SendResult{}, err
	}
	term, err := r.inspectVisibleTerminal(ctx, req.Session, req.Target, roots)
	if err != nil {
		return SendResult{}, err
	}
	if !term.OwnedByTether && !req.AllowExternal {
		return SendResult{}, domain.NewError("HERDR_NOT_OWNED", fmt.Sprintf("herdr-core terminal %q does not carry label owner=tether; pass allow_external=true to authorize mutating an external terminal", req.Target))
	}
	if isBlockedOSCStatus(term.OSC7501) {
		return SendResult{}, domain.NewError("HERDR_PANE_BLOCKED", fmt.Sprintf("herdr-core terminal %q is blocked (%s); inspect via herdr_read and ask Master before responding", req.Target, term.OSC7501))
	}
	if err := r.airlock(ctx, term.Session, term.Target, r.getenv); err != nil {
		return SendResult{}, err
	}

	argv := []string{"send", "--json"}
	if req.Wait {
		argv = append(argv, "--wait", "--timeout", "25")
	}
	argv = append(argv, term.Target, "--", req.Input)

	if _, err := r.execHC(ctx, req.Session, argv...); err != nil {
		return SendResult{}, err
	}

	res := SendResult{
		Target:  term.Target,
		Runtime: RuntimeCore,
		Session: term.Session,
		Sent:    true,
	}
	if req.Wait {
		sb, readErr := r.Read(ctx, ReadRequest{Session: req.Session, Target: term.Target, Lines: clampReadLines(0, cfg)}, roots, cfg)
		if readErr == nil {
			res.Scrollback = &sb
		}
	}
	return res, nil
}

// Close terminates an `owner=tether` (or allow_external: true) hc terminal via `hc kill --json <terminal>` followed by best-effort `hc rm --json <terminal>`.
func (r *CoreRuntime) Close(ctx context.Context, req CloseRequest, roots []string, _ config.Config) (CloseResult, error) {
	if _, err := r.ensureReady(ctx, req.Session); err != nil {
		return CloseResult{}, err
	}
	term, err := r.inspectVisibleTerminal(ctx, req.Session, req.Target, roots)
	if err != nil {
		return CloseResult{}, err
	}
	if !term.OwnedByTether && !req.AllowExternal {
		return CloseResult{}, domain.NewError("HERDR_NOT_OWNED", fmt.Sprintf("herdr-core terminal %q does not carry label owner=tether; pass allow_external=true to authorize closing an external terminal", req.Target))
	}
	if err := r.airlock(ctx, term.Session, term.Target, r.getenv); err != nil {
		return CloseResult{}, err
	}

	if _, err := r.execHC(ctx, req.Session, "kill", "--json", term.Target); err != nil {
		return CloseResult{}, err
	}
	// Best-effort removal of finished terminal entry.
	_, _ = r.execHC(ctx, req.Session, "rm", "--json", term.Target)

	return CloseResult{
		Target:  term.Target,
		Runtime: RuntimeCore,
		Session: term.Session,
		Closed:  true,
	}, nil
}
