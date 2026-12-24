// Fake herdr-core (hc 0.1.20+) CLI binary used by tests/integration and tests/e2e via TETHER_HC_BIN.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

var slugRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

type hcStatus struct {
	State string `json:"state"`
	Kind  string `json:"kind,omitempty"`
}

type hcTerminal struct {
	Address    string            `json:"address"`
	Name       string            `json:"name,omitempty"`
	State      string            `json:"state"`
	Session    string            `json:"session"`
	CWD        string            `json:"cwd"`
	Argv       []string          `json:"argv,omitempty"`
	Labels     map[string]string `json:"labels"`
	Status     hcStatus          `json:"status"`
	Scrollback []string          `json:"scrollback,omitempty"`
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
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(raw, &st)
		}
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

func currentSession() string {
	if s := strings.TrimSpace(os.Getenv("HC_SESSION")); s != "" {
		return s
	}
	return "default"
}

func failHC(statePath string, st hcState, code int, msg string) {
	_ = saveState(statePath, st)
	_, _ = fmt.Fprintln(os.Stderr, "fake-hc: "+msg)
	os.Exit(code)
}

func main() {
	statePath := os.Getenv("FAKE_HC_STATE")
	st := loadState(statePath)

	args := os.Args[1:]
	st.Invocations = append(st.Invocations, hcInvocation{
		Args: args,
		Env:  captureEnv(),
	})

	if os.Getenv("FAKE_HC_OFFLINE") == "1" {
		failHC(statePath, st, 1, "herdr-core server is not running")
	}

	if len(args) == 0 {
		failHC(statePath, st, 2, "bare hc interactive picker is forbidden in tests")
	}

	// Reject deprecated v0.1.0 verbs/flags and forbidden lifecycle commands immediately.
	if slices.Contains([]string{"server", "list", "close"}, args[0]) {
		failHC(statePath, st, 2, fmt.Sprintf("forbidden or deprecated hc verb %q", args[0]))
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		if slices.Contains([]string{"--target", "--input", "--command", "--force"}, a) {
			failHC(statePath, st, 2, fmt.Sprintf("forbidden or deprecated hc flag %q", a))
		}
	}

	sess := currentSession()
	verb := args[0]
	rest := args[1:]

	switch verb {
	case "ls":
		includeAll := slices.Contains(rest, "--all")
		out := make([]hcTerminal, 0, len(st.Terminals))
		for _, term := range st.Terminals {
			termSess := term.Session
			if termSess == "" {
				termSess = "default"
			}
			if termSess != sess {
				continue
			}
			if !includeAll && term.State == "finished" {
				continue
			}
			out = append(out, term)
		}
		_ = saveState(statePath, st)
		_ = json.NewEncoder(os.Stdout).Encode(out)

	case "get":
		target := ""
		for _, a := range rest {
			if a == "--json" {
				continue
			}
			if !strings.HasPrefix(a, "-") {
				target = a
			}
		}
		if target == "" {
			failHC(statePath, st, 2, "hc get requires <TERMINAL>")
		}
		_ = saveState(statePath, st)
		for _, term := range st.Terminals {
			termSess := term.Session
			if termSess == "" {
				termSess = "default"
			}
			if termSess == sess && (term.Address == target || term.Name == target) {
				_ = json.NewEncoder(os.Stdout).Encode(term)
				return
			}
		}
		failHC(statePath, st, 1, fmt.Sprintf("terminal %q not found in HC_SESSION=%s", target, sess))

	case "run":
		bg, noParent, noNotify, jsonOut := false, false, false, false
		cwd, name := "", ""
		labels := map[string]string{}
		var argv []string
		for i := 0; i < len(rest); i++ {
			if rest[i] == "--" {
				argv = append([]string{}, rest[i+1:]...)
				break
			}
			switch rest[i] {
			case "--bg":
				bg = true
			case "--json":
				jsonOut = true
			case "--no-parent":
				noParent = true
			case "--no-notify":
				noNotify = true
			case "--cwd":
				if i+1 < len(rest) {
					i++
					cwd = rest[i]
				}
			case "--name":
				if i+1 < len(rest) {
					i++
					name = rest[i]
				}
			case "--label":
				if i+1 < len(rest) {
					i++
					if k, v, ok := strings.Cut(rest[i], "="); ok {
						labels[k] = v
					}
				}
			default:
				if !strings.HasPrefix(rest[i], "-") {
					argv = append(argv, rest[i])
				}
			}
		}
		if !bg || !jsonOut || !noParent || !noNotify || labels["owner"] != "tether" {
			failHC(statePath, st, 2, "hc run requires --bg --json --no-parent --no-notify --label owner=tether")
		}
		if name != "" && !slugRe.MatchString(name) {
			failHC(statePath, st, 2, fmt.Sprintf("invalid hc --name %q", name))
		}
		addr := fmt.Sprintf("t%d", st.NextID)
		st.NextID++
		var sb []string
		if len(argv) > 0 {
			sb = append(sb, "$ "+strings.Join(argv, " "))
		}
		term := hcTerminal{
			Address:    addr,
			Name:       name,
			State:      "live",
			Session:    sess,
			CWD:        cwd,
			Argv:       argv,
			Labels:     labels,
			Status:     hcStatus{State: "running"},
			Scrollback: sb,
		}
		st.Terminals = append(st.Terminals, term)
		_ = saveState(statePath, st)
		_ = json.NewEncoder(os.Stdout).Encode(term)

	case "read":
		lines := 500
		target := ""
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "--json":
			case "--lines":
				if i+1 < len(rest) {
					i++
					_, _ = fmt.Sscanf(rest[i], "%d", &lines)
				}
			default:
				if !strings.HasPrefix(rest[i], "-") {
					target = rest[i]
				}
			}
		}
		if target == "" {
			failHC(statePath, st, 2, "hc read requires <TERMINAL>")
		}
		_ = saveState(statePath, st)
		for _, term := range st.Terminals {
			termSess := term.Session
			if termSess == "" {
				termSess = "default"
			}
			if termSess == sess && (term.Address == target || term.Name == target) {
				sb := term.Scrollback
				if lines > 0 && len(sb) > lines {
					sb = sb[len(sb)-lines:]
				}
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
					"address": term.Address,
					"status":  term.Status,
					"lines":   sb,
					"text":    strings.Join(sb, "\n"),
				})
				return
			}
		}
		failHC(statePath, st, 1, fmt.Sprintf("terminal %q not found in HC_SESSION=%s", target, sess))

	case "send":
		var pos []string
		afterSep := false
		for i := 0; i < len(rest); i++ {
			if !afterSep && rest[i] == "--" {
				afterSep = true
				continue
			}
			if !afterSep {
				switch rest[i] {
				case "--json", "--wait":
					continue
				case "--timeout", "--if":
					if i+1 < len(rest) {
						i++
					}
					continue
				}
			}
			pos = append(pos, rest[i])
		}
		if len(pos) < 2 {
			failHC(statePath, st, 2, "hc send requires <TERMINAL> <TEXT>")
		}
		target, text := pos[0], pos[1]
		for idx := range st.Terminals {
			termSess := st.Terminals[idx].Session
			if termSess == "" {
				termSess = "default"
			}
			if termSess == sess && (st.Terminals[idx].Address == target || st.Terminals[idx].Name == target) {
				st.Terminals[idx].Scrollback = append(st.Terminals[idx].Scrollback, text)
				_ = saveState(statePath, st)
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"address": st.Terminals[idx].Address, "sent": true})
				return
			}
		}
		failHC(statePath, st, 1, fmt.Sprintf("terminal %q not found in HC_SESSION=%s", target, sess))

	case "kill":
		target := ""
		for _, a := range rest {
			if a != "--json" && !strings.HasPrefix(a, "-") {
				target = a
			}
		}
		if target == "" {
			failHC(statePath, st, 2, "hc kill requires <TERMINAL>")
		}
		for idx := range st.Terminals {
			termSess := st.Terminals[idx].Session
			if termSess == "" {
				termSess = "default"
			}
			if termSess == sess && (st.Terminals[idx].Address == target || st.Terminals[idx].Name == target) {
				st.Terminals[idx].State = "finished"
				_ = saveState(statePath, st)
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"address": st.Terminals[idx].Address, "state": "finished"})
				return
			}
		}
		failHC(statePath, st, 1, fmt.Sprintf("terminal %q not found in HC_SESSION=%s", target, sess))

	case "rm":
		target := ""
		for _, a := range rest {
			if a != "--json" && !strings.HasPrefix(a, "-") {
				target = a
			}
		}
		if target == "" {
			failHC(statePath, st, 2, "hc rm requires <TERMINAL>")
		}
		for idx, term := range st.Terminals {
			termSess := term.Session
			if termSess == "" {
				termSess = "default"
			}
			if termSess == sess && (term.Address == target || term.Name == target) {
				if term.State != "finished" {
					failHC(statePath, st, 1, fmt.Sprintf("terminal %q is still live; run hc kill first", target))
				}
				st.Terminals = append(st.Terminals[:idx], st.Terminals[idx+1:]...)
				_ = saveState(statePath, st)
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"address": term.Address, "removed": true})
				return
			}
		}
		failHC(statePath, st, 1, fmt.Sprintf("terminal %q not found in HC_SESSION=%s", target, sess))

	default:
		failHC(statePath, st, 2, fmt.Sprintf("unknown hc 0.1.20+ subcommand %q", verb))
	}
}
