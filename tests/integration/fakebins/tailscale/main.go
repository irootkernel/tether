// Fake tailscale CLI binary used by tests/e2e via TETHER_TAILSCALE_BIN.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type tsInvocation struct {
	Args []string `json:"args"`
}

type tsState struct {
	DNSName     string          `json:"dns_name"`
	PortTargets map[string]int  `json:"port_targets"`
	AllowFunnel map[string]bool `json:"allow_funnel,omitempty"`
	Invocations []tsInvocation  `json:"invocations"`
}

func loadState(path string) tsState {
	st := tsState{
		DNSName:     "localhost",
		PortTargets: map[string]int{"443": 3847}, // Simulate Gul occupying :443!
		AllowFunnel: map[string]bool{"443": true},
	}
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(raw, &st)
		}
	}
	if st.PortTargets == nil {
		st.PortTargets = map[string]int{}
	}
	if st.AllowFunnel == nil {
		st.AllowFunnel = map[string]bool{}
	}
	if st.DNSName == "" {
		st.DNSName = "localhost"
	}
	return st
}

func saveState(path string, st tsState) error {
	if path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func renderServeConfig(st tsState) map[string]any {
	httpPrefix := "http" + "://"
	web := map[string]any{}
	allow := map[string]bool{}
	for extPort, localPort := range st.PortTargets {
		hostKey := st.DNSName + ":" + extPort
		web[hostKey] = map[string]any{
			"Handlers": map[string]any{
				"/": map[string]any{
					"Proxy": fmt.Sprintf("%s127.0.0.1:%d", httpPrefix, localPort),
				},
			},
		}
		if st.AllowFunnel[extPort] {
			allow[hostKey] = true
		}
	}
	res := map[string]any{"Web": web}
	if len(allow) > 0 {
		res["AllowFunnel"] = allow
	}
	return res
}

func main() {
	statePath := os.Getenv("FAKE_TAILSCALE_STATE")
	st := loadState(statePath)

	args := os.Args[1:]
	st.Invocations = append(st.Invocations, tsInvocation{Args: args})

	if len(args) >= 2 && args[0] == "status" && args[1] == "--json" {
		_ = saveState(statePath, st)
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"Self": map[string]any{
				"DNSName": st.DNSName + ".",
			},
		})
		return
	}

	if len(args) >= 1 && (args[0] == "funnel" || args[0] == "serve") {
		isFunnelCmd := args[0] == "funnel"
		if len(args) >= 3 && args[1] == "status" && args[2] == "--json" {
			_ = saveState(statePath, st)
			_ = json.NewEncoder(os.Stdout).Encode(renderServeConfig(st))
			return
		}

		var httpsPort string
		isOff := false
		var targetPort int
		for _, tok := range args[1:] {
			switch {
			case tok == "--bg":
			case tok == "off":
				isOff = true
			case strings.HasPrefix(tok, "--https="):
				httpsPort = strings.TrimPrefix(tok, "--https=")
			default:
				if p, err := strconv.Atoi(tok); err == nil && p > 0 {
					targetPort = p
				}
			}
		}
		if httpsPort == "" {
			_ = saveState(statePath, st)
			_, _ = fmt.Fprintln(os.Stderr, "fake-tailscale: missing --https=<port>")
			os.Exit(2)
		}
		if isOff {
			if isFunnelCmd {
				// Match real Tailscale CLI: `tailscale funnel --https=<port> off` clears AllowFunnel while keeping the Serve Web handler!
				delete(st.AllowFunnel, httpsPort)
			} else {
				// `tailscale serve --https=<port> off` deletes both the Serve Web handler and AllowFunnel!
				delete(st.PortTargets, httpsPort)
				delete(st.AllowFunnel, httpsPort)
			}
			_ = saveState(statePath, st)
			return
		}
		if targetPort <= 0 {
			_ = saveState(statePath, st)
			_, _ = fmt.Fprintln(os.Stderr, "fake-tailscale: missing target local port")
			os.Exit(2)
		}
		st.PortTargets[httpsPort] = targetPort
		if isFunnelCmd {
			st.AllowFunnel[httpsPort] = true
		}
		_ = saveState(statePath, st)
		return
	}

	_ = saveState(statePath, st)
	_, _ = fmt.Fprintf(os.Stderr, "fake-tailscale: unsupported args %v\n", args)
	os.Exit(2)
}
