// Package cli implements TIDE-CLI argument parsing, daemon/OAuth/room subcommand routing, and output rendering for tether.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
)

// Version is the semantic version reported by tether version surfaces.
const Version = "0.1.0"

// Run executes a tether CLI invocation against injected streams and returns a TIDE-CLI exit code (0, 1, or 2).
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprintf(stdout, "tether v%s — Mac-local Remote MCP, Herdr, Aquarium, and Room host bridge\n", Version)
		return 0
	}

	switch args[0] {
	case "version", "--version":
		jsonOut := false
		for _, flag := range args[1:] {
			if flag == "--json" {
				jsonOut = true
			} else {
				_, _ = fmt.Fprintf(stderr, "tether: unsupported version flag %q in bootstrap skeleton\n", flag)
				return 2
			}
		}
		if jsonOut {
			payload := map[string]string{
				"name":    "tether",
				"version": Version,
			}
			enc := json.NewEncoder(stdout)
			_ = enc.Encode(payload)
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "tether v%s\n", Version)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "tether: subcommand %q is scheduled for EPIC-001..005 implementation\n", args[0])
		return 2
	}
}
