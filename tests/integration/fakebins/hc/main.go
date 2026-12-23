// Fake herdr-core (hc) CLI binary used by tests/integration and tests/e2e via TETHER_HC_BIN.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type hcTerminal struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	CWD        string            `json:"cwd"`
	Labels     map[string]string `json:"labels"`
	OSC7501    string            `json:"osc_7501"`
	Scrollback []string          `json:"scrollback"`
}

type hcInvocation struct {
	Args []string          `json:"args"`
	Env  map[string]string `json:"env"`
}

type hcState struct {
	NextID      int            `json:"next_id"`
	Terminals   []hcTerminal   `json:"terminals"`
	Invocations []hcInvocation `json:"invocations"`
}

func loadState(path string) hcState {
	st := hcState{NextID: 1}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	if st.NextID < 1 {
		st.NextID = 1
	}
	return st
}

func saveState(path string, st hcState) error {
	if path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func captureEnv() map[string]string {
	out := map[string]string{}
	for _, k := range []string{"AQUARIUM_CONTEXT", "HERDR_PANE_ID", "HERDR_TAB_ID", "HERDR_WORKSPACE_ID", "HC_SESSION", "HC_SOCKET"} {
		if v, ok := os.LookupEnv(k); ok {
			out[k] = v
		}
	}
	return out
}

func main() {
	statePath := os.Getenv("FAKE_HC_STATE")
	st := loadState(statePath)

	args := os.Args[1:]
	st.Invocations = append(st.Invocations, hcInvocation{
		Args: args,
		Env:  captureEnv(),
	})

	if len(args) > 0 && args[0] == "server" {
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintln(os.Stderr, "fake-hc: forbidden `hc server` lifecycle mutation")
		os.Exit(2)
	}

	var clean []string
	for _, a := range args {
		if a == "--json" {
			continue
		}
		clean = append(clean, a)
	}
	if len(clean) == 0 {
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintln(os.Stderr, "fake-hc: missing subcommand")
		os.Exit(2)
	}

	switch clean[0] {
	case "list":
		_ = saveState(statePath, st)
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"terminals": st.Terminals})

	case "run":
		bg, noParent, noNotify := false, false, false
		cwd, name, command := "", "", ""
		labels := map[string]string{}
		for i := 1; i < len(clean); i++ {
			switch clean[i] {
			case "--bg":
				bg = true
			case "--no-parent":
				noParent = true
			case "--no-notify":
				noNotify = true
			case "--cwd":
				if i+1 < len(clean) {
					i++
					cwd = clean[i]
				}
			case "--name":
				if i+1 < len(clean) {
					i++
					name = clean[i]
				}
			case "--command":
				if i+1 < len(clean) {
					i++
					command = clean[i]
				}
			case "--label":
				if i+1 < len(clean) {
					i++
					if k, v, ok := strings.Cut(clean[i], "="); ok {
						labels[k] = v
					}
				}
			}
		}
		if !bg || !noParent || !noNotify || labels["owner"] != "tether" {
			_ = saveState(statePath, st)
			_, _ = fmt.Fprintln(os.Stderr, "fake-hc: run requires --bg --no-parent --no-notify --label owner=tether")
			os.Exit(2)
		}
		id := fmt.Sprintf("hc-%d", st.NextID)
		st.NextID++
		var sb []string
		if command != "" {
			sb = append(sb, "$ "+command)
		}
		term := hcTerminal{
			ID:         id,
			Name:       name,
			CWD:        cwd,
			Labels:     labels,
			OSC7501:    "running",
			Scrollback: sb,
		}
		st.Terminals = append(st.Terminals, term)
		_ = saveState(statePath, st)
		_ = json.NewEncoder(os.Stdout).Encode(term)

	case "read":
		target := ""
		lines := 500
		for i := 1; i < len(clean); i++ {
			switch clean[i] {
			case "--target":
				if i+1 < len(clean) {
					i++
					target = clean[i]
				}
			case "--lines":
				if i+1 < len(clean) {
					i++
					_, _ = fmt.Sscanf(clean[i], "%d", &lines)
				}
			}
		}
		_ = saveState(statePath, st)
		for _, term := range st.Terminals {
			if term.ID == target {
				sb := term.Scrollback
				if lines > 0 && len(sb) > lines {
					sb = sb[len(sb)-lines:]
				}
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
					"id":      term.ID,
					"osc7501": term.OSC7501,
					"lines":   sb,
					"text":    strings.Join(sb, "\n"),
				})
				return
			}
		}
		_, _ = fmt.Fprintf(os.Stderr, "fake-hc: terminal %q not found\n", target)
		os.Exit(1)

	case "send":
		target, input := "", ""
		for i := 1; i < len(clean); i++ {
			switch clean[i] {
			case "--target":
				if i+1 < len(clean) {
					i++
					target = clean[i]
				}
			case "--input":
				if i+1 < len(clean) {
					i++
					input = clean[i]
				}
			}
		}
		for idx := range st.Terminals {
			if st.Terminals[idx].ID == target {
				st.Terminals[idx].Scrollback = append(st.Terminals[idx].Scrollback, input)
				_ = saveState(statePath, st)
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"id": target, "sent": true})
				return
			}
		}
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintf(os.Stderr, "fake-hc: terminal %q not found\n", target)
		os.Exit(1)

	case "close":
		target := ""
		for i := 1; i < len(clean); i++ {
			if clean[i] == "--target" && i+1 < len(clean) {
				i++
				target = clean[i]
			}
		}
		for idx, term := range st.Terminals {
			if term.ID == target {
				st.Terminals = append(st.Terminals[:idx], st.Terminals[idx+1:]...)
				_ = saveState(statePath, st)
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"id": target, "closed": true})
				return
			}
		}
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintf(os.Stderr, "fake-hc: terminal %q not found\n", target)
		os.Exit(1)

	default:
		_ = saveState(statePath, st)
		_, _ = fmt.Fprintf(os.Stderr, "fake-hc: unknown subcommand %q\n", clean[0])
		os.Exit(2)
	}
}
