// Fake herdr-tui CLI binary used by tests/integration and tests/e2e via TETHER_HERDR_BIN.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type paneRecord struct {
	PaneID        string   `json:"pane_id"`
	WorkspaceID   string   `json:"workspace_id"`
	Session       string   `json:"session,omitempty"`
	Title         string   `json:"title"`
	CWD           string   `json:"cwd"`
	ForegroundCWD string   `json:"foreground_cwd"`
	AgentStatus   string   `json:"agent_status"`
	Scrollback    []string `json:"scrollback"`
	Focused       bool     `json:"focused"`
}

type invocationRecord struct {
	Args []string          `json:"args"`
	Env  map[string]string `json:"env"`
}

type fakeState struct {
	NextID      int                `json:"next_id"`
	Panes       []paneRecord       `json:"panes"`
	Invocations []invocationRecord `json:"invocations"`
}

func loadState(path string) fakeState {
	st := fakeState{NextID: 1}
	data, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(data, &st)
	}
	if st.NextID < 1 {
		st.NextID = 1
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

func main() {
	statePath := os.Getenv("FAKE_HERDR_STATE")
	st := loadState(statePath)

	args := os.Args[1:]
	st.Invocations = append(st.Invocations, invocationRecord{
		Args: args,
		Env:  captureRelevantEnv(),
	})

	var session string
	var clean []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--session" && i+1 < len(args) {
			session = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(args[i], "--session=") {
			session = strings.TrimPrefix(args[i], "--session=")
			continue
		}
		if args[i] == "--json" {
			continue
		}
		clean = append(clean, args[i])
	}

	if len(clean) == 0 {
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintln(os.Stderr, "fake-herdr: missing subcommand")
		os.Exit(2)
	}

	switch clean[0] {
	case "list":
		_ = saveState(statePath, st)
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"session": session,
			"panes":   st.Panes,
		})
	case "open":
		noFocus := false
		workspaceID := ""
		cwd := ""
		title := ""
		command := ""
		for i := 1; i < len(clean); i++ {
			switch clean[i] {
			case "--no-focus":
				noFocus = true
			case "--workspace-id":
				if i+1 < len(clean) {
					i++
					workspaceID = clean[i]
				}
			case "--cwd":
				if i+1 < len(clean) {
					i++
					cwd = clean[i]
				}
			case "--title", "--name":
				if i+1 < len(clean) {
					i++
					title = clean[i]
				}
			case "--command":
				if i+1 < len(clean) {
					i++
					command = clean[i]
				}
			}
		}
		if !noFocus || workspaceID == "" {
			_ = saveState(statePath, st)
			_, _ = fmt.Fprintln(os.Stderr, "fake-herdr: open requires --no-focus and explicit --workspace-id")
			os.Exit(2)
		}
		id := fmt.Sprintf("pane-%d", st.NextID)
		st.NextID++
		var sb []string
		if command != "" {
			sb = append(sb, "$ "+command)
		}
		rec := paneRecord{
			PaneID:        id,
			WorkspaceID:   workspaceID,
			Session:       session,
			Title:         title,
			CWD:           cwd,
			ForegroundCWD: cwd,
			AgentStatus:   "idle",
			Scrollback:    sb,
			Focused:       false,
		}
		st.Panes = append(st.Panes, rec)
		_ = saveState(statePath, st)
		_ = json.NewEncoder(os.Stdout).Encode(rec)

	case "read":
		paneID := ""
		lines := 500
		for i := 1; i < len(clean); i++ {
			switch clean[i] {
			case "--pane-id":
				if i+1 < len(clean) {
					i++
					paneID = clean[i]
				}
			case "--lines":
				if i+1 < len(clean) {
					i++
					_, _ = fmt.Sscanf(clean[i], "%d", &lines)
				}
			}
		}
		_ = saveState(statePath, st)
		for _, p := range st.Panes {
			if p.PaneID == paneID {
				sb := p.Scrollback
				if lines > 0 && len(sb) > lines {
					sb = sb[len(sb)-lines:]
				}
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
					"pane_id": p.PaneID,
					"lines":   sb,
					"text":    strings.Join(sb, "\n"),
				})
				return
			}
		}
		_, _ = fmt.Fprintf(os.Stderr, "fake-herdr: pane %q not found\n", paneID)
		os.Exit(1)

	case "send":
		noFocus := false
		paneID := ""
		input := ""
		for i := 1; i < len(clean); i++ {
			switch clean[i] {
			case "--no-focus":
				noFocus = true
			case "--pane-id":
				if i+1 < len(clean) {
					i++
					paneID = clean[i]
				}
			case "--input":
				if i+1 < len(clean) {
					i++
					input = clean[i]
				}
			}
		}
		if !noFocus || paneID == "" {
			_ = saveState(statePath, st)
			_, _ = fmt.Fprintln(os.Stderr, "fake-herdr: send requires --no-focus and explicit --pane-id")
			os.Exit(2)
		}
		for idx := range st.Panes {
			if st.Panes[idx].PaneID == paneID {
				st.Panes[idx].Scrollback = append(st.Panes[idx].Scrollback, input)
				_ = saveState(statePath, st)
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"pane_id": paneID, "sent": true})
				return
			}
		}
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintf(os.Stderr, "fake-herdr: pane %q not found\n", paneID)
		os.Exit(1)

	case "close":
		noFocus := false
		paneID := ""
		for i := 1; i < len(clean); i++ {
			switch clean[i] {
			case "--no-focus":
				noFocus = true
			case "--pane-id":
				if i+1 < len(clean) {
					i++
					paneID = clean[i]
				}
			}
		}
		if !noFocus || paneID == "" {
			_ = saveState(statePath, st)
			_, _ = fmt.Fprintln(os.Stderr, "fake-herdr: close requires --no-focus and explicit --pane-id")
			os.Exit(2)
		}
		for idx, p := range st.Panes {
			if p.PaneID == paneID {
				st.Panes = append(st.Panes[:idx], st.Panes[idx+1:]...)
				_ = saveState(statePath, st)
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"pane_id": paneID, "closed": true})
				return
			}
		}
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintf(os.Stderr, "fake-herdr: pane %q not found\n", paneID)
		os.Exit(1)

	default:
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintf(os.Stderr, "fake-herdr: unknown subcommand %q\n", clean[0])
		os.Exit(2)
	}
}
