// Package cli implements TIDE-CLI argument parsing, interactive init, daemon/OAuth/room subcommand routing, and output rendering for tether.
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
	return RunWithIO(args, os.Stdin, stdout, stderr, os.Getenv, os.UserHomeDir, nil)
}

// RunWithEnv executes a tether CLI invocation with injected environment and home resolvers.
func RunWithEnv(args []string, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	return RunWithIO(args, os.Stdin, stdout, stderr, getenv, userHomeDir, nil)
}

// RunWithHooks executes a tether CLI invocation with injected environment resolvers and daemon composition hooks.
func RunWithHooks(args []string, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error), buildHooks DaemonHooksBuilder) int {
	return RunWithIO(args, os.Stdin, stdout, stderr, getenv, userHomeDir, buildHooks)
}

// RunWithIO executes a tether CLI invocation with injected stdin/stdout/stderr streams, environment resolvers, and daemon hooks.
func RunWithIO(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error), buildHooks DaemonHooksBuilder) int {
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

	// Collect leading flags before the subcommand token while leaving subcommand arguments ordered intact.
	var leadingFlags []string
	subIdx := -1
	for i, tok := range args {
		if tok == "--" {
			if i+1 < len(args) {
				subIdx = i + 1
			}
			break
		}
		if strings.HasPrefix(tok, "-") && tok != "-" {
			leadingFlags = append(leadingFlags, tok)
			continue
		}
		subIdx = i
		break
	}

	if subIdx < 0 {
		hasHelp := false
		hasVersion := false
		for _, f := range leadingFlags {
			switch f {
			case "-h", "--help":
				hasHelp = true
			case "--version":
				hasVersion = true
			}
		}
		if hasHelp && !hasVersion {
			for _, f := range leadingFlags {
				if f != "-h" && f != "--help" {
					return usageError(stdout, stderr, jsonRequested, fmt.Sprintf("unsupported flag %q with --help", f))
				}
			}
			printRootHelp(stdout)
			return 0
		}
		if hasVersion {
			rest := make([]string, 0, len(leadingFlags)-1)
			for _, f := range leadingFlags {
				if f != "--version" {
					rest = append(rest, f)
				}
			}
			return runVersion(rest, stdout, stderr)
		}
		return usageError(stdout, stderr, jsonRequested, fmt.Sprintf("unknown flag %q", leadingFlags[0]))
	}

	subcmd := args[subIdx]
	subArgs := make([]string, 0, len(leadingFlags)+len(args)-subIdx-1)
	subArgs = append(subArgs, leadingFlags...)
	subArgs = append(subArgs, args[subIdx+1:]...)

	if subcmd == "help" {
		if len(leadingFlags) > 0 {
			return usageError(stdout, stderr, jsonRequested, fmt.Sprintf("unsupported flag %q for help", leadingFlags[0]))
		}
		return runHelpTopic(args[subIdx+1:], stdout, stderr, jsonRequested)
	}
	if containsHelpFlag(subArgs) {
		return printSubcommandHelp(subcmd, stdout, stderr, jsonRequested)
	}

	switch subcmd {
	case "init":
		return runInit(subArgs, stdin, stdout, stderr, getenv, userHomeDir)
	case "version":
		return runVersion(subArgs, stdout, stderr)
	case "doctor":
		return runDoctor(subArgs, stdout, stderr, getenv, userHomeDir)
	case "config":
		return runConfig(subArgs, stdout, stderr, getenv, userHomeDir)
	case "clean":
		return runClean(subArgs, jsonRequested, stdout, stderr, getenv, userHomeDir)
	case "daemon":
		return runDaemon(subArgs, jsonRequested, stdout, stderr, getenv, userHomeDir, buildHooks)
	case "oauth":
		return runOAuth(subArgs, jsonRequested, stdin, stdout, stderr, getenv, userHomeDir)
	case "room":
		return runRoom(subArgs, jsonRequested, stdout, stderr, getenv, userHomeDir)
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

func containsHelpFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "-h" || a == "--help" {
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

func runVersion(args []string, stdout, stderr io.Writer) int {
	jsonMode := hasJSONFlag(args)
	contractMode := false
	for _, tok := range args {
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--contract":
			contractMode = true
		case strings.HasPrefix(tok, "-"):
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for version", tok))
		default:
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected argument %q for version", tok))
		}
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

func runDoctor(args []string, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	jsonMode := hasJSONFlag(args)
	contractMode := false
	for _, tok := range args {
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--contract":
			contractMode = true
		case tok == "-C" || strings.HasPrefix(tok, "-C=") || tok == "--target" || strings.HasPrefix(tok, "--target="):
			return usageError(stdout, stderr, jsonMode, "doctor operates at global scope only (target_kind: none) and rejects -C/--target")
		case strings.HasPrefix(tok, "-"):
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for doctor", tok))
		default:
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected argument %q for doctor", tok))
		}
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
		_, _ = fmt.Fprintf(stdout, "tether v%s — %s (service: %s)\n", Version, report.Status, report.ServiceState)
		for _, chk := range report.Checks {
			_, _ = fmt.Fprintf(stdout, "[%s] %s: %s\n", chk.Status, chk.ID, chk.Summary)
		}
		for _, rem := range report.Remediation {
			_, _ = fmt.Fprintf(stdout, "  fix: %s\n", rem)
		}
	}

	if report.Status == "ready" {
		return 0
	}
	return 1
}

func runConfig(args []string, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	jsonMode := hasJSONFlag(args)
	var (
		dryRun      bool
		yesFlag     bool
		positionals []string
	)
	for _, tok := range args {
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--dry-run":
			dryRun = true
		case tok == "--yes":
			yesFlag = true
		case strings.HasPrefix(tok, "-"):
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for config", tok))
		default:
			positionals = append(positionals, tok)
		}
	}
	if len(positionals) != 1 {
		return usageError(stdout, stderr, jsonMode, "expected exactly one config action: show, init, or reset")
	}

	action := positionals[0]
	if action != "show" && action != "init" && action != "reset" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown config action %q (expected show, init, or reset)", action))
	}
	if (dryRun || yesFlag) && action != "reset" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--dry-run and --yes are only supported with `config reset` (got %q)", action))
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
		_, _ = fmt.Fprintf(stdout, "# config_path: %s\n%s", config.ConfigPath(home), cfg.FormatFlatYAML())
		return 0

	case "init":
		cfg, err := config.Init(home)
		if err != nil {
			if errors.Is(err, config.ErrConfigAlreadyExists) {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("%s already exists; use `tether config reset --yes` to restore defaults", config.ConfigPath(home)))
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
		if _, _, err := config.ValidateSocketBudget(home); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "CONFIG_RESET_FAILED", err.Error())
		}
		if err := config.VerifyHomeReadOnly(home); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "CONFIG_RESET_FAILED", err.Error())
		}
		if dryRun {
			defCfg := config.Default()
			if jsonMode {
				_ = tide.WriteEnvelopeOK(stdout, map[string]any{
					"home":        home,
					"config_path": config.ConfigPath(home),
					"dry_run":     true,
					"reset":       false,
					"config":      defCfg,
				})
				return 0
			}
			_, _ = fmt.Fprintf(stdout, "dry-run: would reset %s\n", config.ConfigPath(home))
			return 0
		}
		if !yesFlag {
			return usageError(stdout, stderr, jsonMode, "config reset requires --yes (or --dry-run to preview without changes)")
		}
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
  tether init [--restart] [--no-launchd] [--no-funnel]
  tether version [--json | --contract --json]
  tether doctor [--json | --contract --json]
  tether config <show | init | reset [--dry-run | --yes]> [--json]
  tether clean (--older-than <Nd> | --all) [--dry-run] [--json]
  tether daemon <run | start | stop | restart | status | install | uninstall> [--funnel-port <443|8443|10000>] [--no-funnel] [--funnel-off] [--json]
  tether oauth <init-client | set-password | pair | status | revoke> [--json]
  tether room <open | turn | wait | read | list | close> [--json]
`, Version)
}

func printSubcommandHelp(topic string, stdout, stderr io.Writer, jsonMode bool) int {
	switch topic {
	case "init":
		_, _ = io.WriteString(stdout, "Usage: tether init [--restart] [--no-launchd] [--no-funnel]\n")
	case "version":
		_, _ = io.WriteString(stdout, "Usage: tether version [--json | --contract --json]\n")
	case "doctor":
		_, _ = io.WriteString(stdout, "Usage: tether doctor [--json | --contract --json]\n")
	case "config":
		_, _ = io.WriteString(stdout, "Usage: tether config <show | init | reset [--dry-run | --yes]> [--json]\n")
	case "clean":
		_, _ = io.WriteString(stdout, "Usage: tether clean (--older-than <Nd> | --all) [--dry-run] [--json]\n")
	case "daemon":
		_, _ = io.WriteString(stdout, "Usage: tether daemon <run | start | stop | restart | status | install | uninstall> [--funnel-port <443|8443|10000>] [--no-funnel] [--funnel-off] [--json]\n")
	case "oauth":
		_, _ = io.WriteString(stdout, "Usage: tether oauth <init-client | set-password | pair | status | revoke> [--json]\n")
	case "room":
		_, _ = io.WriteString(stdout, "Usage: tether room <open | turn | wait | read | list | close> [--json]\n")
	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown help topic %q", topic))
	}
	return 0
}
