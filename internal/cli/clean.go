package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/tide"
)

func runClean(args []string, jsonMode bool, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	var (
		allFlag      bool
		dryRun       bool
		hasOlderThan bool
		olderThanRaw string
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--all":
			allFlag = true
		case tok == "--dry-run":
			dryRun = true
		case tok == "-C" || strings.HasPrefix(tok, "-C=") || tok == "--target" || strings.HasPrefix(tok, "--target="):
			return usageError(stdout, stderr, jsonMode, "clean operates at global scope only and rejects -C/--target")
		case tok == "--older-than":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--older-than requires a duration argument such as 14d")
			}
			i++
			hasOlderThan = true
			olderThanRaw = args[i]
		case strings.HasPrefix(tok, "--older-than="):
			hasOlderThan = true
			olderThanRaw = strings.TrimPrefix(tok, "--older-than=")
		case strings.HasPrefix(tok, "-"):
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for clean", tok))
		default:
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected argument %q for clean", tok))
		}
	}

	if allFlag == hasOlderThan {
		return usageError(stdout, stderr, jsonMode, "clean requires exactly one of --all or --older-than <Nd>")
	}

	var dur time.Duration
	if hasOlderThan {
		parsed, err := daemon.ParseOlderThan(olderThanRaw)
		if err != nil {
			return usageError(stdout, stderr, jsonMode, err.Error())
		}
		dur = parsed
	}

	home, err := config.ResolveHome(getenv, userHomeDir)
	if err != nil {
		return runtimeError(stdout, stderr, jsonMode, "HOME_RESOLUTION_FAILED", err.Error())
	}

	rep, err := daemon.Clean(home, daemon.CleanOptions{
		All:       allFlag,
		OlderThan: dur,
		DryRun:    dryRun,
	})
	if err != nil {
		return runtimeError(stdout, stderr, jsonMode, "CLEAN_FAILED", err.Error())
	}

	if jsonMode {
		_ = tide.WriteEnvelopeOK(stdout, rep)
		return 0
	}

	prefix := "cleaned"
	if dryRun {
		prefix = "dry-run clean"
	}
	_, _ = fmt.Fprintf(stdout, "%s (%s): %d item(s), %d bytes (preserved: config.yaml, oauth/)\n", prefix, rep.Mode, len(rep.Removed), rep.RemovedBytes)
	return 0
}
