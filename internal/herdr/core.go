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

// CoreRuntime implements Runtime against `herdr-core` (`hc`, `TETHER_HC_BIN` seam) using `--label owner=tether` isolation.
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

func (r *CoreRuntime) execJSON(ctx context.Context, subArgs ...string) ([]byte, error) {
	if len(subArgs) > 0 && subArgs[0] == "server" {
		return nil, &domain.Error{
			Code:    "HERDR_CORE_FORBIDDEN_ACTION",
			Message: "tether never starts or stops the herdr-core server",
		}
	}
	args := make([]string, 0, len(subArgs)+1)
	args = append(args, subArgs...)
	args = append(args, "--json")

	var extra []string
	for _, k := range []string{"HC_SESSION", "HC_SOCKET"} {
		if val := strings.TrimSpace(r.getenv(k)); val != "" {
			extra = append(extra, k+"="+val)
		}
	}
	env := scrubbedRuntimeEnv(os.Environ(), extra...)

	stdout, stderr, err := r.runner(ctx, r.binary(), args, env)
	if err != nil {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = err.Error()
		}
		return nil, &domain.Error{
			Code:    "HERDR_CORE_EXEC_FAILED",
			Message: fmt.Sprintf("hc %s failed: %s", subArgs[0], msg),
		}
	}
	return stdout, nil
}

type rawHCTerminal struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	CWD      string            `json:"cwd"`
	Labels   map[string]string `json:"labels"`
	OSC7501  string            `json:"osc_7501"`
	OSC7501B string            `json:"osc7501"`
	Status   string            `json:"status"`
}

func (t rawHCTerminal) oscStatus() string {
	if t.OSC7501 != "" {
		return t.OSC7501
	}
	if t.OSC7501B != "" {
		return t.OSC7501B
	}
	return t.Status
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

// DiscoverActiveSessions probes herdr-core availability.
func (r *CoreRuntime) DiscoverActiveSessions(ctx context.Context, _ config.Config) ([]string, error) {
	if _, err := r.execJSON(ctx, "list"); err != nil {
		return nil, err
	}
	return []string{DefaultSessionName}, nil
}

// List returns hc terminals inside workspace_roots, `owner=tether` terminals, or `aq:*` / `subagent_pane` agent panes.
func (r *CoreRuntime) List(ctx context.Context, _ string, roots []string, _ config.Config) ([]SessionInfo, []PaneInfo, error) {
	stdout, err := r.execJSON(ctx, "list")
	if err != nil {
		return nil, nil, err
	}

	var envelope struct {
		Terminals []rawHCTerminal `json:"terminals"`
	}
	if err := json.Unmarshal(stdout, &envelope); err != nil {
		if arrErr := json.Unmarshal(stdout, &envelope.Terminals); arrErr != nil {
			return nil, nil, fmt.Errorf("decode hc list json: %w", err)
		}
	}

	var visible []PaneInfo
	for _, term := range envelope.Terminals {
		if term.ID == "" {
			continue
		}
		owned := term.isOwnedByTether()
		inWS := pathWithinRoots(term.CWD, roots)
		agent := term.isAquariumAgentPane()
		if !owned && !inWS && !agent {
			continue
		}
		visible = append(visible, PaneInfo{
			Target:        term.ID,
			Runtime:       RuntimeCore,
			Name:          term.Name,
			CWD:           term.CWD,
			OSC7501:       term.oscStatus(),
			Labels:        term.Labels,
			OwnedByTether: owned,
		})
	}
	return []SessionInfo{{Runtime: RuntimeCore, Session: DefaultSessionName, Default: true, Reachable: true, PaneCount: len(visible)}}, visible, nil
}

// Open launches a background hc terminal carrying `--bg --no-parent --no-notify --label owner=tether`.
func (r *CoreRuntime) Open(ctx context.Context, req OpenRequest, _ []string, _ config.Config) (PaneInfo, error) {
	argv := []string{
		"run",
		"--bg",
		"--no-parent",
		"--no-notify",
		"--label", "owner=tether",
		"--cwd", req.WorkspaceDir,
	}
	if strings.TrimSpace(req.Name) != "" {
		argv = append(argv, "--name", strings.TrimSpace(req.Name))
	}
	if strings.TrimSpace(req.Command) != "" {
		argv = append(argv, "--command", req.Command)
	}

	stdout, err := r.execJSON(ctx, argv...)
	if err != nil {
		return PaneInfo{}, err
	}

	var created rawHCTerminal
	if err := json.Unmarshal(stdout, &created); err != nil || created.ID == "" {
		return PaneInfo{}, &domain.Error{
			Code:    "HERDR_CORE_PROTOCOL_ERROR",
			Message: "hc run did not return a valid terminal id",
		}
	}

	labels := created.Labels
	if len(labels) == 0 {
		labels = map[string]string{"owner": "tether"}
	}
	return PaneInfo{
		Target:        created.ID,
		Runtime:       RuntimeCore,
		Name:          created.Name,
		CWD:           req.WorkspaceDir,
		OSC7501:       created.oscStatus(),
		Labels:        labels,
		OwnedByTether: true,
	}, nil
}

func (r *CoreRuntime) verifyVisibleTerminal(ctx context.Context, target string, roots []string, cfg config.Config) (PaneInfo, error) {
	_, list, err := r.List(ctx, "", roots, cfg)
	if err != nil {
		return PaneInfo{}, err
	}
	for _, p := range list {
		if p.Target == target {
			return p, nil
		}
	}
	return PaneInfo{}, &domain.Error{
		Code:    "HERDR_PANE_NOT_FOUND",
		Message: fmt.Sprintf("herdr-core terminal %q was not found in scoped workspace/agent view", target),
	}
}

// Read returns bounded unwrapped scrollback and OSC 7501 status from a visible hc terminal.
func (r *CoreRuntime) Read(ctx context.Context, req ReadRequest, roots []string, cfg config.Config) (ReadResult, error) {
	term, err := r.verifyVisibleTerminal(ctx, req.Target, roots, cfg)
	if err != nil {
		return ReadResult{}, err
	}

	stdout, err := r.execJSON(ctx,
		"read",
		"--target", req.Target,
		"--lines", strconv.Itoa(req.Lines),
	)
	if err != nil {
		return ReadResult{}, err
	}

	var parsed struct {
		OSC7501  string   `json:"osc_7501"`
		OSC7501B string   `json:"osc7501"`
		Lines    []string `json:"lines"`
		Text     string   `json:"text"`
	}
	if err := json.Unmarshal(stdout, &parsed); err != nil {
		return ReadResult{}, fmt.Errorf("decode hc read json: %w", err)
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
	osc := parsed.OSC7501
	if osc == "" {
		osc = parsed.OSC7501B
	}
	if osc == "" {
		osc = term.OSC7501
	}

	return ReadResult{
		Target:  req.Target,
		Runtime: RuntimeCore,
		OSC7501: osc,
		Lines:   parsed.Lines,
		Text:    parsed.Text,
	}, nil
}

// Send writes input to an `owner=tether` (or allow_external: true) hc terminal.
func (r *CoreRuntime) Send(ctx context.Context, req SendRequest, roots []string, cfg config.Config) (SendResult, error) {
	term, err := r.verifyVisibleTerminal(ctx, req.Target, roots, cfg)
	if err != nil {
		return SendResult{}, err
	}
	if !term.OwnedByTether && !req.AllowExternal {
		return SendResult{}, &domain.Error{
			Code:    "HERDR_NOT_OWNED",
			Message: fmt.Sprintf("herdr-core terminal %q does not carry label owner=tether; pass allow_external=true to authorize mutating an external terminal", req.Target),
		}
	}

	if _, err := r.execJSON(ctx, "send", "--target", req.Target, "--input", req.Input); err != nil {
		return SendResult{}, err
	}

	res := SendResult{
		Target:  req.Target,
		Runtime: RuntimeCore,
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

// Close closes an `owner=tether` (or allow_external: true) hc terminal.
func (r *CoreRuntime) Close(ctx context.Context, req CloseRequest, roots []string, cfg config.Config) (CloseResult, error) {
	term, err := r.verifyVisibleTerminal(ctx, req.Target, roots, cfg)
	if err != nil {
		return CloseResult{}, err
	}
	if !term.OwnedByTether && !req.AllowExternal {
		return CloseResult{}, &domain.Error{
			Code:    "HERDR_NOT_OWNED",
			Message: fmt.Sprintf("herdr-core terminal %q does not carry label owner=tether; pass allow_external=true to authorize closing an external terminal", req.Target),
		}
	}

	if _, err := r.execJSON(ctx, "close", "--target", req.Target); err != nil {
		return CloseResult{}, err
	}

	return CloseResult{
		Target:  req.Target,
		Runtime: RuntimeCore,
		Closed:  true,
	}, nil
}
