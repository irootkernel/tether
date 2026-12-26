package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"tether/internal/config"
	"tether/internal/domain"
)

// CoreRuntime implements Runtime against `herdr-core` (`hc 0.1.20+`, `TETHER_HC_BIN` seam, Herdr Desktop `Herdr.app`) using `--label owner=tether` isolation and `HC_SESSION` routing.
type CoreRuntime struct {
	getenv func(string) string
	runner CLIRunner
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
		getenv: getenv,
		runner: runner,
	}
}

func (r *CoreRuntime) Name() string { return RuntimeCore }

func (r *CoreRuntime) binary() string {
	if b := strings.TrimSpace(r.getenv("TETHER_HC_BIN")); b != "" {
		return b
	}
	return "hc"
}

func (r *CoreRuntime) effectiveSessionName(requested string) string {
	return firstNonEmpty(requested, r.getenv("HC_SESSION"), DefaultSessionName)
}

func (r *CoreRuntime) execHC(ctx context.Context, session string, subArgs ...string) ([]byte, error) {
	if len(subArgs) > 0 && subArgs[0] == "server" {
		return nil, domain.NewError("HERDR_CORE_FORBIDDEN_ACTION", "tether never starts or stops the herdr-core server")
	}

	var extra []string
	if eff := firstNonEmpty(session, r.getenv("HC_SESSION")); eff != "" {
		extra = append(extra, "HC_SESSION="+eff)
	}
	if sock := strings.TrimSpace(r.getenv("HC_SOCKET")); sock != "" {
		extra = append(extra, "HC_SOCKET="+sock)
	}
	env := scrubbedRuntimeEnv(os.Environ(), extra...)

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
	if strings.HasPrefix(t.Name, "aq:") {
		return true
	}
	for k, v := range t.Labels {
		if strings.HasPrefix(k, "aq:") || k == "subagent_pane" || strings.HasPrefix(v, "aq:") {
			return true
		}
	}
	return false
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
	sess := r.effectiveSessionName("")
	if _, err := r.execHC(ctx, "", "ls", "--json"); err != nil {
		return nil, err
	}
	return []string{sess}, nil
}

// List returns live hc terminals inside workspace_roots, `owner=tether` terminals, or `aq:*` / `subagent_pane` agent panes via `hc ls --json`.
func (r *CoreRuntime) List(ctx context.Context, session string, roots []string, _ config.Config) ([]SessionInfo, []PaneInfo, error) {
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

// Open launches a background hc terminal via `hc run --bg --json --no-parent --no-notify --label owner=tether --cwd <dir> [--name <slug>] [-- /bin/zsh -lc <cmd>]`.
func (r *CoreRuntime) Open(ctx context.Context, req OpenRequest, _ []string, _ config.Config) (PaneInfo, error) {
	name, err := validateCoreName(req.Name)
	if err != nil {
		return PaneInfo{}, err
	}
	effSess := r.effectiveSessionName(req.Session)

	argv := []string{
		"run",
		"--bg",
		"--json",
		"--no-parent",
		"--no-notify",
		"--label", "owner=tether",
		"--cwd", req.WorkspaceDir,
	}
	if name != "" {
		argv = append(argv, "--name", name)
	}
	if cmdText := strings.TrimSpace(req.Command); cmdText != "" {
		argv = append(argv, "--", "/bin/zsh", "-lc", cmdText)
	}

	stdout, err := r.execHC(ctx, req.Session, argv...)
	if err != nil {
		return PaneInfo{}, err
	}

	var created rawHCTerminal
	if err := json.Unmarshal(stdout, &created); err != nil || created.targetID() == "" {
		return PaneInfo{}, domain.NewError("HERDR_CORE_PROTOCOL_ERROR", "hc run did not return a valid terminal address/id")
	}

	labels := created.Labels
	if len(labels) == 0 {
		labels = map[string]string{"owner": "tether"}
	}
	return PaneInfo{
		Target:        created.targetID(),
		Runtime:       RuntimeCore,
		Session:       effSess,
		Name:          firstNonEmpty(created.Name, name),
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
	term, err := r.inspectVisibleTerminal(ctx, req.Session, req.Target, roots)
	if err != nil {
		return ReadResult{}, err
	}

	lines := clampReadLines(req.Lines, cfg)
	stdout, err := r.execHC(ctx, req.Session,
		"read",
		"--json",
		"--lines", strconv.Itoa(lines),
		req.Target,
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
		Target:  req.Target,
		Runtime: RuntimeCore,
		Session: term.Session,
		OSC7501: osc,
		Lines:   outLines,
		Text:    outText,
	}, nil
}

// Send writes input to an `owner=tether` (or allow_external: true) hc terminal via `hc send --json [--wait --timeout 25] <terminal> -- <input>`, never passing `--force`.
func (r *CoreRuntime) Send(ctx context.Context, req SendRequest, roots []string, cfg config.Config) (SendResult, error) {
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

	argv := []string{"send", "--json"}
	if req.Wait {
		argv = append(argv, "--wait", "--timeout", "25")
	}
	argv = append(argv, req.Target, "--", req.Input)

	if _, err := r.execHC(ctx, req.Session, argv...); err != nil {
		return SendResult{}, err
	}

	res := SendResult{
		Target:  req.Target,
		Runtime: RuntimeCore,
		Session: term.Session,
		Sent:    true,
	}
	if req.Wait {
		sb, readErr := r.Read(ctx, ReadRequest{Session: req.Session, Target: req.Target, Lines: clampReadLines(0, cfg)}, roots, cfg)
		if readErr == nil {
			res.Scrollback = &sb
		}
	}
	return res, nil
}

// Close terminates an `owner=tether` (or allow_external: true) hc terminal via `hc kill --json <terminal>` followed by best-effort `hc rm --json <terminal>`.
func (r *CoreRuntime) Close(ctx context.Context, req CloseRequest, roots []string, _ config.Config) (CloseResult, error) {
	term, err := r.inspectVisibleTerminal(ctx, req.Session, req.Target, roots)
	if err != nil {
		return CloseResult{}, err
	}
	if !term.OwnedByTether && !req.AllowExternal {
		return CloseResult{}, domain.NewError("HERDR_NOT_OWNED", fmt.Sprintf("herdr-core terminal %q does not carry label owner=tether; pass allow_external=true to authorize closing an external terminal", req.Target))
	}

	if _, err := r.execHC(ctx, req.Session, "kill", "--json", req.Target); err != nil {
		return CloseResult{}, err
	}
	// Best-effort removal of finished terminal entry.
	_, _ = r.execHC(ctx, req.Session, "rm", "--json", req.Target)

	return CloseResult{
		Target:  req.Target,
		Runtime: RuntimeCore,
		Session: term.Session,
		Closed:  true,
	}, nil
}
