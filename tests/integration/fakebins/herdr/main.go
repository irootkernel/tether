// Fake herdr 0.9.5+ CLI binary used by tests/integration and tests/e2e via TETHER_HERDR_BIN.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type workspaceRecord struct {
	WorkspaceID string `json:"workspace_id"`
	Number      int    `json:"number"`
	Label       string `json:"label"`
	Focused     bool   `json:"focused"`
	PaneCount   int    `json:"pane_count"`
	TabCount    int    `json:"tab_count"`
	ActiveTabID string `json:"active_tab_id"`
	AgentStatus string `json:"agent_status"`
}

type tabRecord struct {
	TabID       string `json:"tab_id"`
	WorkspaceID string `json:"workspace_id"`
	Number      int    `json:"number"`
	Label       string `json:"label"`
	Focused     bool   `json:"focused"`
	PaneCount   int    `json:"pane_count"`
	AgentStatus string `json:"agent_status"`
}

type paneRecord struct {
	PaneID        string   `json:"pane_id"`
	TerminalID    string   `json:"terminal_id"`
	WorkspaceID   string   `json:"workspace_id"`
	TabID         string   `json:"tab_id"`
	Label         string   `json:"label,omitempty"`
	Title         string   `json:"title,omitempty"`
	CWD           string   `json:"cwd"`
	ForegroundCWD string   `json:"foreground_cwd"`
	AgentStatus   string   `json:"agent_status"`
	Focused       bool     `json:"focused"`
	Revision      int      `json:"revision"`
	Scrollback    []string `json:"scrollback,omitempty"`
}

type sessionState struct {
	Name       string            `json:"name"`
	Default    bool              `json:"default"`
	Running    bool              `json:"running"`
	NextWS     int               `json:"next_ws"`
	NextTab    int               `json:"next_tab"`
	NextPane   int               `json:"next_pane"`
	Workspaces []workspaceRecord `json:"workspaces"`
	Tabs       []tabRecord       `json:"tabs"`
	Panes      []paneRecord      `json:"panes"`
}

type invocationRecord struct {
	Args []string          `json:"args"`
	Env  map[string]string `json:"env"`
}

type fakeState struct {
	Initialized bool                     `json:"initialized"`
	SessionList []string                 `json:"session_list"`
	Sessions    map[string]*sessionState `json:"sessions"`
	Invocations []invocationRecord       `json:"invocations"`
}

func initSessionsFromEnv(st *fakeState) {
	if st.Sessions == nil {
		st.Sessions = map[string]*sessionState{}
	}
	if st.Initialized {
		return
	}
	st.Initialized = true
	spec := strings.TrimSpace(os.Getenv("FAKE_HERDR_SESSIONS"))
	if spec == "none" {
		st.SessionList = []string{"default"}
		st.Sessions["default"] = &sessionState{
			Name: "default", Default: true, Running: false, NextWS: 1, NextTab: 1, NextPane: 1,
		}
		return
	}
	if spec == "" {
		st.SessionList = []string{"default"}
		st.Sessions["default"] = &sessionState{
			Name: "default", Default: true, Running: true, NextWS: 1, NextTab: 1, NextPane: 1,
		}
		return
	}
	st.SessionList = []string{"default"}
	st.Sessions["default"] = &sessionState{
		Name: "default", Default: true, Running: false, NextWS: 1, NextTab: 1, NextPane: 1,
	}
	for _, raw := range strings.Split(spec, ",") {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if name == "default" {
			st.Sessions["default"].Running = true
			continue
		}
		if _, exists := st.Sessions[name]; !exists {
			st.SessionList = append(st.SessionList, name)
			st.Sessions[name] = &sessionState{
				Name: name, Default: false, Running: true, NextWS: 1, NextTab: 1, NextPane: 1,
			}
		}
	}
}

func loadState(path string) fakeState {
	var st fakeState
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &st)
		}
	}
	initSessionsFromEnv(&st)
	for _, s := range st.Sessions {
		if s.NextWS < 1 {
			s.NextWS = 1
		}
		if s.NextTab < 1 {
			s.NextTab = 1
		}
		if s.NextPane < 1 {
			s.NextPane = 1
		}
	}
	return st
}

func saveState(path string, st fakeState) error {
	if path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func captureRelevantEnv() map[string]string {
	out := map[string]string{}
	for _, key := range []string{"AQUARIUM_CONTEXT", "HERDR_PANE_ID", "HERDR_TAB_ID", "HERDR_WORKSPACE_ID"} {
		if val, ok := os.LookupEnv(key); ok {
			out[key] = val
		}
	}
	return out
}

func writeAPISuccess(result map[string]any) {
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"id":     "cli:ok",
		"result": result,
	})
}

func failAPI(statePath string, st fakeState, exitCode int, code, msg string) {
	_ = saveState(statePath, st)
	_ = json.NewEncoder(os.Stderr).Encode(map[string]any{
		"id": "cli:err",
		"error": map[string]any{
			"code":    code,
			"message": msg,
		},
	})
	os.Exit(exitCode)
}

func main() {
	statePath := os.Getenv("FAKE_HERDR_STATE")
	st := loadState(statePath)

	args := os.Args[1:]
	st.Invocations = append(st.Invocations, invocationRecord{
		Args: args,
		Env:  captureRelevantEnv(),
	})

	sessionName := "default"
	rest := args
	if len(rest) >= 2 && rest[0] == "--session" {
		sessionName = rest[1]
		rest = rest[2:]
	} else if len(rest) >= 1 && strings.HasPrefix(rest[0], "--session=") {
		sessionName = strings.TrimPrefix(rest[0], "--session=")
		rest = rest[1:]
	}

	if len(rest) == 0 {
		failAPI(statePath, st, 2, "invalid_cli", "bare herdr interactive TUI attach is forbidden in non-interactive tests")
	}

	// Reject deprecated v0.1.0 flat subcommands so regressions fail immediately.
	if slices.Contains([]string{"list", "open", "read", "send", "close"}, rest[0]) {
		failAPI(statePath, st, 2, "deprecated_verb", fmt.Sprintf("deprecated flat verb %q is not valid in herdr 0.9.5+", rest[0]))
	}

	// `herdr session list --json`
	if rest[0] == "session" {
		if len(rest) < 2 || rest[1] != "list" || !slices.Contains(rest[2:], "--json") {
			failAPI(statePath, st, 2, "invalid_cli", "expected `herdr session list --json`")
		}
		var out []map[string]any
		for _, name := range st.SessionList {
			s := st.Sessions[name]
			if s == nil {
				continue
			}
			out = append(out, map[string]any{
				"name":        s.Name,
				"default":     s.Default,
				"running":     s.Running,
				"session_dir": "/tmp/fake-herdr/" + s.Name,
				"socket_path": "/tmp/fake-herdr/" + s.Name + "/herdr.sock",
			})
		}
		_ = saveState(statePath, st)
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"sessions": out})
		return
	}

	// Socket commands in herdr 0.9.5+ do NOT accept `--json`.
	if slices.Contains(rest, "--json") {
		failAPI(statePath, st, 2, "unexpected_flag", "herdr 0.9.5+ socket commands do not accept --json")
	}

	sess := st.Sessions[sessionName]
	if sess == nil || !sess.Running {
		failAPI(statePath, st, 1, "server_not_running", fmt.Sprintf("no herdr server is running for session %q", sessionName))
	}

	if len(rest) < 2 {
		failAPI(statePath, st, 2, "invalid_cli", "missing nested subcommand")
	}
	group, sub := rest[0], rest[1]
	subArgs := rest[2:]

	switch group + " " + sub {
	case "workspace list":
		_ = saveState(statePath, st)
		ws := sess.Workspaces
		if ws == nil {
			ws = []workspaceRecord{}
		}
		writeAPISuccess(map[string]any{"type": "workspace_list", "workspaces": ws})

	case "workspace create":
		noFocus := false
		cwd, label := "", ""
		for i := 0; i < len(subArgs); i++ {
			switch subArgs[i] {
			case "--no-focus":
				noFocus = true
			case "--cwd":
				if i+1 < len(subArgs) {
					i++
					cwd = subArgs[i]
				}
			case "--label":
				if i+1 < len(subArgs) {
					i++
					label = subArgs[i]
				}
			}
		}
		if !noFocus {
			failAPI(statePath, st, 2, "focus_violation", "workspace create requires --no-focus")
		}
		if label == "" && cwd != "" {
			label = filepath.Base(cwd)
		}
		wsNum := sess.NextWS
		sess.NextWS++
		wsID := fmt.Sprintf("w%d", wsNum)
		tabID := fmt.Sprintf("%s:t%d", wsID, sess.NextTab)
		sess.NextTab++
		paneID := fmt.Sprintf("%s:p%d", wsID, sess.NextPane)
		sess.NextPane++

		wsRec := workspaceRecord{
			WorkspaceID: wsID, Number: wsNum, Label: label, Focused: false,
			PaneCount: 1, TabCount: 1, ActiveTabID: tabID, AgentStatus: "idle",
		}
		tabRec := tabRecord{
			TabID: tabID, WorkspaceID: wsID, Number: 1, Label: label,
			Focused: false, PaneCount: 1, AgentStatus: "idle",
		}
		paneRec := paneRecord{
			PaneID: paneID, TerminalID: "term-" + paneID, WorkspaceID: wsID, TabID: tabID,
			Label: label, Title: label, CWD: cwd, ForegroundCWD: cwd,
			AgentStatus: "idle", Focused: false, Revision: 1,
		}
		sess.Workspaces = append(sess.Workspaces, wsRec)
		sess.Tabs = append(sess.Tabs, tabRec)
		sess.Panes = append(sess.Panes, paneRec)
		_ = saveState(statePath, st)
		writeAPISuccess(map[string]any{
			"type":      "workspace_created",
			"workspace": wsRec,
			"tab":       tabRec,
			"root_pane": paneRec,
		})

	case "tab create":
		noFocus := false
		wsID, cwd, label := "", "", ""
		for i := 0; i < len(subArgs); i++ {
			switch subArgs[i] {
			case "--no-focus":
				noFocus = true
			case "--workspace":
				if i+1 < len(subArgs) {
					i++
					wsID = subArgs[i]
				}
			case "--cwd":
				if i+1 < len(subArgs) {
					i++
					cwd = subArgs[i]
				}
			case "--label":
				if i+1 < len(subArgs) {
					i++
					label = subArgs[i]
				}
			}
		}
		if !noFocus || wsID == "" {
			failAPI(statePath, st, 2, "invalid_cli", "tab create requires --workspace <wN> and --no-focus")
		}
		wsFound := false
		for idx := range sess.Workspaces {
			if sess.Workspaces[idx].WorkspaceID == wsID {
				wsFound = true
				sess.Workspaces[idx].TabCount++
				sess.Workspaces[idx].PaneCount++
				break
			}
		}
		if !wsFound {
			// Auto-register workspace stub if tests seed panes directly or pass explicit w1.
			sess.Workspaces = append(sess.Workspaces, workspaceRecord{
				WorkspaceID: wsID, Number: sess.NextWS, Label: wsID, PaneCount: 1, TabCount: 1, AgentStatus: "idle",
			})
			sess.NextWS++
		}
		tabNum := sess.NextTab
		sess.NextTab++
		tabID := fmt.Sprintf("%s:t%d", wsID, tabNum)
		paneID := fmt.Sprintf("%s:p%d", wsID, sess.NextPane)
		sess.NextPane++
		if label == "" && cwd != "" {
			label = filepath.Base(cwd)
		}
		tabRec := tabRecord{
			TabID: tabID, WorkspaceID: wsID, Number: tabNum, Label: label,
			Focused: false, PaneCount: 1, AgentStatus: "idle",
		}
		paneRec := paneRecord{
			PaneID: paneID, TerminalID: "term-" + paneID, WorkspaceID: wsID, TabID: tabID,
			Label: label, Title: label, CWD: cwd, ForegroundCWD: cwd,
			AgentStatus: "idle", Focused: false, Revision: 1,
		}
		sess.Tabs = append(sess.Tabs, tabRec)
		sess.Panes = append(sess.Panes, paneRec)
		_ = saveState(statePath, st)
		writeAPISuccess(map[string]any{
			"type":      "tab_created",
			"tab":       tabRec,
			"root_pane": paneRec,
		})

	case "pane list":
		filterWS := ""
		for i := 0; i < len(subArgs); i++ {
			if subArgs[i] == "--workspace" && i+1 < len(subArgs) {
				i++
				filterWS = subArgs[i]
			}
		}
		panes := make([]paneRecord, 0, len(sess.Panes))
		for _, p := range sess.Panes {
			if filterWS == "" || p.WorkspaceID == filterWS {
				panes = append(panes, p)
			}
		}
		_ = saveState(statePath, st)
		writeAPISuccess(map[string]any{"type": "pane_list", "panes": panes})

	case "pane get":
		if len(subArgs) < 1 {
			failAPI(statePath, st, 2, "invalid_cli", "pane get requires <pane_id>")
		}
		paneID := subArgs[len(subArgs)-1]
		_ = saveState(statePath, st)
		for _, p := range sess.Panes {
			if p.PaneID == paneID {
				writeAPISuccess(map[string]any{"type": "pane_info", "pane": p})
				return
			}
		}
		failAPI(statePath, st, 1, "pane_not_found", fmt.Sprintf("pane %q not found in session %q", paneID, sessionName))

	case "pane read":
		source := "recent"
		lines := 500
		paneID := ""
		for i := 0; i < len(subArgs); i++ {
			switch subArgs[i] {
			case "--source":
				if i+1 < len(subArgs) {
					i++
					source = subArgs[i]
				}
			case "--lines":
				if i+1 < len(subArgs) {
					i++
					_, _ = fmt.Sscanf(subArgs[i], "%d", &lines)
				}
			case "--format":
				if i+1 < len(subArgs) {
					i++
				}
			default:
				if !strings.HasPrefix(subArgs[i], "-") {
					paneID = subArgs[i]
				}
			}
		}
		_ = saveState(statePath, st)
		for _, p := range sess.Panes {
			if p.PaneID == paneID {
				sb := p.Scrollback
				truncated := false
				if lines > 0 && len(sb) > lines {
					sb = sb[len(sb)-lines:]
					truncated = true
				}
				writeAPISuccess(map[string]any{
					"type": "pane_read",
					"read": map[string]any{
						"pane_id":      p.PaneID,
						"workspace_id": p.WorkspaceID,
						"tab_id":       p.TabID,
						"source":       source,
						"format":       "text",
						"text":         strings.Join(sb, "\n"),
						"revision":     p.Revision,
						"truncated":    truncated,
					},
				})
				return
			}
		}
		failAPI(statePath, st, 1, "pane_not_found", fmt.Sprintf("pane %q not found in session %q", paneID, sessionName))

	case "pane run":
		var pos []string
		afterSep := false
		for _, a := range subArgs {
			if !afterSep && a == "--" {
				afterSep = true
				continue
			}
			pos = append(pos, a)
		}
		if len(pos) < 2 {
			failAPI(statePath, st, 2, "invalid_cli", "pane run requires <pane_id> <command>...")
		}
		paneID := pos[0]
		cmdText := strings.Join(pos[1:], " ")
		for idx := range sess.Panes {
			if sess.Panes[idx].PaneID == paneID {
				sess.Panes[idx].Scrollback = append(sess.Panes[idx].Scrollback, "$ "+cmdText)
				sess.Panes[idx].Revision++
				_ = saveState(statePath, st)
				writeAPISuccess(map[string]any{"type": "pane_run", "pane_id": paneID})
				return
			}
		}
		failAPI(statePath, st, 1, "pane_not_found", fmt.Sprintf("pane %q not found in session %q", paneID, sessionName))

	case "pane send-text":
		var pos []string
		afterSep := false
		for _, a := range subArgs {
			if !afterSep && a == "--" {
				afterSep = true
				continue
			}
			pos = append(pos, a)
		}
		if len(pos) < 2 {
			failAPI(statePath, st, 2, "invalid_cli", "pane send-text requires <pane_id> <text>")
		}
		paneID, text := pos[0], pos[1]
		text = strings.TrimPrefix(text, "\x1b[200~")
		text = strings.TrimSuffix(text, "\x1b[201~")
		for idx := range sess.Panes {
			if sess.Panes[idx].PaneID == paneID {
				for _, line := range strings.Split(text, "\n") {
					sess.Panes[idx].Scrollback = append(sess.Panes[idx].Scrollback, line)
				}
				sess.Panes[idx].Revision++
				_ = saveState(statePath, st)
				writeAPISuccess(map[string]any{"type": "pane_send_text", "pane_id": paneID})
				return
			}
		}
		failAPI(statePath, st, 1, "pane_not_found", fmt.Sprintf("pane %q not found in session %q", paneID, sessionName))

	case "pane send-keys":
		if len(subArgs) < 2 {
			failAPI(statePath, st, 2, "invalid_cli", "pane send-keys requires <pane_id> <key>...")
		}
		paneID := subArgs[0]
		for idx := range sess.Panes {
			if sess.Panes[idx].PaneID == paneID {
				sess.Panes[idx].Revision++
				_ = saveState(statePath, st)
				writeAPISuccess(map[string]any{"type": "pane_send_keys", "pane_id": paneID})
				return
			}
		}
		failAPI(statePath, st, 1, "pane_not_found", fmt.Sprintf("pane %q not found in session %q", paneID, sessionName))

	case "pane close":
		if len(subArgs) < 1 {
			failAPI(statePath, st, 2, "invalid_cli", "pane close requires <pane_id>")
		}
		paneID := subArgs[0]
		for idx, p := range sess.Panes {
			if p.PaneID == paneID {
				sess.Panes = append(sess.Panes[:idx], sess.Panes[idx+1:]...)
				_ = saveState(statePath, st)
				writeAPISuccess(map[string]any{"type": "pane_closed", "pane_id": paneID})
				return
			}
		}
		failAPI(statePath, st, 1, "pane_not_found", fmt.Sprintf("pane %q not found in session %q", paneID, sessionName))

	case "agent list":
		_ = saveState(statePath, st)
		writeAPISuccess(map[string]any{"type": "agent_list", "agents": []any{}})

	default:
		failAPI(statePath, st, 2, "unknown_command", fmt.Sprintf("unknown herdr 0.9.5+ command %q", group+" "+sub))
	}
}
