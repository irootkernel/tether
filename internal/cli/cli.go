// Package cli implements TIDE-CLI argument parsing, daemon/OAuth/room subcommand routing, and output rendering for tether.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"tether/internal/config"
	"tether/internal/tide"
)

// Version is the semantic version reported by tether version surfaces.
const Version = "0.1.0"

// Run executes a tether CLI invocation against injected streams and returns a TIDE-CLI exit code (0, 1, or 2).
func Run(args []string, stdout, stderr io.Writer) int {
	return RunWithEnv(args, stdout, stderr, os.Getenv, os.UserHomeDir)
}

// RunWithEnv executes a tether CLI invocation with injected environment and home resolvers.
func RunWithEnv(args []string, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	if getenv == nil {
		getenv = os.Getenv
	}
	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}

	jsonRequested := hasJSONFlag(args)

	if len(args) == 0 {
		printRootHelp(stdout)
		return 0
	}

	// Extract leading global flags (`--json`, `--contract`, `-h`, `--help`, `--version`) while supporting flags anywhere.
	var positionals []string
	var flagTokens []string
	afterDoubleDash := false
	for _, tok := range args {
		if afterDoubleDash {
			positionals = append(positionals, tok)
			continue
		}
		if tok == "--" {
			afterDoubleDash = true
			continue
		}
		if strings.HasPrefix(tok, "-") && tok != "-" {
			flagTokens = append(flagTokens, tok)
		} else {
			positionals = append(positionals, tok)
		}
	}

	// Handle `--version` when no subcommand is specified.
	if len(positionals) == 0 {
		hasHelp := false
		hasVersion := false
		for _, f := range flagTokens {
			switch f {
			case "-h", "--help":
				hasHelp = true
			case "--version":
				hasVersion = true
			}
		}
		if hasHelp && !hasVersion {
			if len(flagTokens) > 1 {
				// Reject extraneous unknown flags combined with --help if invalid.
				for _, f := range flagTokens {
					if f != "-h" && f != "--help" {
						return usageError(stdout, stderr, jsonRequested, fmt.Sprintf("unsupported flag %q with --help", f))
					}
				}
			}
			printRootHelp(stdout)
			return 0
		}
		if hasVersion {
			rest := make([]string, 0, len(flagTokens)-1)
			for _, f := range flagTokens {
				if f != "--version" {
					rest = append(rest, f)
				}
			}
			return runVersion(rest, nil, stdout, stderr)
		}
		return usageError(stdout, stderr, jsonRequested, fmt.Sprintf("unknown flag %q", flagTokens[0]))
	}

	subcmd := positionals[0]
	subPos := positionals[1:]

	// Subcommand `--help` / `-h` handling when no conflicting flags exist.
	if subcmd == "help" {
		if len(flagTokens) > 0 {
			return usageError(stdout, stderr, jsonRequested, fmt.Sprintf("unsupported flag %q for help", flagTokens[0]))
		}
		return runHelpTopic(subPos, stdout, stderr, jsonRequested)
	}
	if containsHelpFlag(flagTokens) {
		return printSubcommandHelp(subcmd, stdout, stderr, jsonRequested)
	}

	switch subcmd {
	case "version":
		return runVersion(flagTokens, subPos, stdout, stderr)
	case "doctor":
		return runDoctor(flagTokens, subPos, stdout, stderr, getenv, userHomeDir)
	case "config":
		return runConfig(flagTokens, subPos, stdout, stderr, getenv, userHomeDir)
	default:
		return usageError(stdout, stderr, jsonRequested, fmt.Sprintf("unknown or unimplemented subcommand %q", subcmd))
	}
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--json" {
			return true
		}
	}
	return false
}

func containsHelpFlag(flags []string) bool {
	for _, f := range flags {
		if f == "-h" || f == "--help" {
			return true
		}
	}
	return false
}

func usageError(stdout, stderr io.Writer, jsonMode bool, msg string) int {
	if jsonMode {
		_ = tide.WriteError(stdout, Version, tide.ErrInvalidUsage, msg, false)
		return 2
	}
	_, _ = fmt.Fprintf(stderr, "tether: %s\n", msg)
	return 2
}

func runtimeError(stdout, stderr io.Writer, jsonMode bool, code, msg string) int {
	if jsonMode {
		_ = tide.WriteEnvelopeError(stdout, code, msg, false)
		return 1
	}
	_, _ = fmt.Fprintf(stderr, "tether: %s\n", msg)
	return 1
}

func runVersion(flags, positionals []string, stdout, stderr io.Writer) int {
	jsonMode := false
	contractMode := false
	for _, f := range flags {
		switch f {
		case "--json":
			jsonMode = true
		case "--contract":
			contractMode = true
		default:
			if hasJSONFlag(flags) {
				_ = tide.WriteError(stdout, Version, tide.ErrInvalidUsage, fmt.Sprintf("unsupported flag %q for version", f), false)
				return 2
			}
			_, _ = fmt.Fprintf(stderr, "tether: unsupported flag %q for version\n", f)
			return 2
		}
	}
	if len(positionals) > 0 {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected argument %q for version", positionals[0]))
	}
	if contractMode && !jsonMode {
		_, _ = io.WriteString(stderr, "tether: --contract requires --json\n")
		return 2
	}
	if contractMode {
		_ = tide.WriteJSON(stdout, tide.BuildContract(Version))
		return 0
	}
	if jsonMode {
		_ = tide.WriteJSON(stdout, tide.ToolIdentity{
			Name:    tide.ToolName,
			Version: Version,
		})
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "tether v%s\n", Version)
	return 0
}

func runDoctor(flags, positionals []string, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	jsonMode := hasJSONFlag(flags)
	contractMode := false
	for _, f := range flags {
		switch {
		case f == "--json":
			jsonMode = true
		case f == "--contract":
			contractMode = true
		case f == "-C" || strings.HasPrefix(f, "-C=") || f == "--target" || strings.HasPrefix(f, "--target="):
			return usageError(stdout, stderr, jsonMode, "doctor operates at global scope only (target_kind: none) and rejects -C/--target")
		default:
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for doctor", f))
		}
	}
	if len(positionals) > 0 {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected argument %q for doctor", positionals[0]))
	}
	if contractMode && !jsonMode {
		_, _ = io.WriteString(stderr, "tether: --contract requires --json\n")
		return 2
	}

	home, homeErr := config.ResolveHome(getenv, userHomeDir)
	report := evaluateDoctor(home, homeErr, getenv)

	if jsonMode {
		_ = tide.WriteJSON(stdout, report)
	} else {
		_, _ = fmt.Fprintf(stdout, "tether doctor: %s (service: %s)\n", report.Status, report.ServiceState)
		for _, chk := range report.Checks {
			_, _ = fmt.Fprintf(stdout, "  [%s] %s: %s\n", chk.Status, chk.ID, chk.Summary)
		}
		for _, rem := range report.Remediation {
			_, _ = fmt.Fprintf(stdout, "  remediation: %s\n", rem)
		}
	}

	if report.Status == "ready" {
		return 0
	}
	return 1
}

func runConfig(flags, positionals []string, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	jsonMode := hasJSONFlag(flags)
	for _, f := range flags {
		if f == "--json" {
			continue
		}
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for config", f))
	}
	if len(positionals) != 1 {
		return usageError(stdout, stderr, jsonMode, "expected exactly one config action: show, init, or reset")
	}

	action := positionals[0]
	if action != "show" && action != "init" && action != "reset" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown config action %q (expected show, init, or reset)", action))
	}

	home, err := config.ResolveHome(getenv, userHomeDir)
	if err != nil {
		return runtimeError(stdout, stderr, jsonMode, "HOME_RESOLUTION_FAILED", err.Error())
	}

	switch action {
	case "show":
		cfg, exists, err := config.Show(home)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "CONFIG_INVALID", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, map[string]any{
				"home":        home,
				"config_path": config.ConfigPath(home),
				"exists":      exists,
				"config":      cfg,
			})
			return 0
		}
		_, _ = io.WriteString(stdout, cfg.FormatFlatYAML())
		return 0

	case "init":
		cfg, err := config.Init(home)
		if err != nil {
			if errors.Is(err, config.ErrConfigAlreadyExists) {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("%s already exists; use `tether config reset` to restore defaults", config.ConfigPath(home)))
			}
			return runtimeError(stdout, stderr, jsonMode, "CONFIG_INIT_FAILED", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, map[string]any{
				"home":        home,
				"config_path": config.ConfigPath(home),
				"created":     true,
				"config":      cfg,
			})
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "initialized %s\n", config.ConfigPath(home))
		return 0

	case "reset":
		cfg, err := config.Reset(home)
		if err != nil {
			return runtimeError(stdout, stderr, jsonMode, "CONFIG_RESET_FAILED", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, map[string]any{
				"home":        home,
				"config_path": config.ConfigPath(home),
				"reset":       true,
				"config":      cfg,
			})
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "reset %s\n", config.ConfigPath(home))
		return 0
	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown config action %q", action))
	}
}

func runHelpTopic(topics []string, stdout, stderr io.Writer, jsonMode bool) int {
	if len(topics) == 0 {
		printRootHelp(stdout)
		return 0
	}
	if len(topics) > 1 {
		return usageError(stdout, stderr, jsonMode, "help accepts at most one subcommand topic")
	}
	return printSubcommandHelp(topics[0], stdout, stderr, jsonMode)
}

func printRootHelp(stdout io.Writer) {
	_, _ = fmt.Fprintf(stdout, `tether v%s — Mac-local Remote MCP, Herdr, Aquarium, and Room host bridge

Usage:
  tether version [--json | --contract --json]
  tether doctor [--json | --contract --json]
  tether config <show | init | reset> [--json]
  tether clean (--older-than <Nd> | --all) [--dry-run] [--json]
  tether daemon <run | start | stop | restart | status> [--json]
  tether oauth <init-client | pair | status | revoke> [--json]
  tether room <open | turn | wait | read | list | close> [--json]
`, Version)
}

func printSubcommandHelp(topic string, stdout, stderr io.Writer, jsonMode bool) int {
	switch topic {
	case "version":
		_, _ = io.WriteString(stdout, "Usage: tether version [--json | --contract --json]\n")
	case "doctor":
		_, _ = io.WriteString(stdout, "Usage: tether doctor [--json | --contract --json]\n")
	case "config":
		_, _ = io.WriteString(stdout, "Usage: tether config <show | init | reset> [--json]\n")
	case "clean":
		_, _ = io.WriteString(stdout, "Usage: tether clean (--older-than <Nd> | --all) [--dry-run] [--json]\n")
	case "daemon":
		_, _ = io.WriteString(stdout, "Usage: tether daemon <run | start | stop | restart | status> [--json]\n")
	case "oauth":
		_, _ = io.WriteString(stdout, "Usage: tether oauth <init-client | pair | status | revoke> [--json]\n")
	case "room":
		_, _ = io.WriteString(stdout, "Usage: tether room <open | turn | wait | read | list | close> [--json]\n")
	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown help topic %q", topic))
	}
	return 0
}
