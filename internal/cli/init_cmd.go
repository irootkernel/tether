package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/oauth"
	"tether/internal/workspace"
)

func parseYesNo(answer string, defaultYes bool) bool {
	s := strings.ToLower(strings.TrimSpace(answer))
	if s == "" {
		return defaultYes
	}
	return s == "y" || s == "yes"
}

func validateSafeWorkspaceRoot(rawDir, tetherHome, userHome string) (string, error) {
	expanded := ExpandTildeDir(rawDir, userHome)
	if expanded == "" {
		return "", errors.New("directory path must not be empty")
	}
	if !filepath.IsAbs(expanded) {
		return "", fmt.Errorf("workspace root %q must be an absolute path (or start with ~/)", rawDir)
	}
	real, err := filepath.EvalSymlinks(expanded)
	if err != nil {
		return "", fmt.Errorf("directory %q does not exist or cannot be resolved: %w", expanded, err)
	}
	fi, err := os.Stat(real)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%q is not an accessible directory", real)
	}
	cleanReal := filepath.Clean(real)
	if cleanReal == string(filepath.Separator) {
		return "", errors.New("refusing filesystem root \"/\" as workspace_roots")
	}
	if userHome != "" {
		realUserHome := cleanRealPath(userHome)
		if cleanReal == realUserHome {
			return "", fmt.Errorf("refusing home root %q directly (would expose ~/.ssh and credentials); choose a project subfolder such as %s", cleanReal, filepath.Join(realUserHome, "Projects"))
		}
		for _, secretRel := range []string{".ssh", ".gnupg", ".aws", ".root-kernel"} {
			secretDir := filepath.Join(realUserHome, secretRel)
			if cleanReal == secretDir || strings.HasPrefix(cleanReal, secretDir+string(filepath.Separator)) {
				return "", fmt.Errorf("refusing sensitive credential directory %q inside workspace_roots", cleanReal)
			}
		}
	}
	if tetherHome != "" {
		realTH := cleanRealPath(tetherHome)
		if cleanReal == realTH || strings.HasPrefix(cleanReal, realTH+string(filepath.Separator)) {
			return "", fmt.Errorf("refusing TETHER_HOME %q inside workspace_roots", cleanReal)
		}
	}
	return cleanReal, nil
}

func cleanRealPath(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(real)
	}
	return filepath.Clean(p)
}

func countDiscoveredGitRepos(root string) int {
	mgr := workspace.NewManager(func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = root
		return cfg, nil
	}, nil, nil)
	locs, err := mgr.DiscoverProjectPaths([]string{root})
	if err != nil {
		return 0
	}
	return len(locs)
}

func suggestWorkspaceRoot(userHome, tetherHome string) string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	cur := cleanRealPath(cwd)
	for cur != string(filepath.Separator) && cur != "." {
		if _, statErr := os.Lstat(filepath.Join(cur, ".git")); statErr == nil {
			parent := filepath.Dir(cur)
			if safe, vErr := validateSafeWorkspaceRoot(parent, tetherHome, userHome); vErr == nil {
				return safe
			}
			if safe, vErr := validateSafeWorkspaceRoot(cur, tetherHome, userHome); vErr == nil {
				return safe
			}
			break
		}
		next := filepath.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	return ""
}

func suggestAquariumPluginRoot(roots []string, userHome string) string {
	var candidates []string
	if userHome != "" {
		candidates = append(candidates, filepath.Join(userHome, ".gemini", "config", "plugins", "aquarium"))
	}
	for _, r := range roots {
		candidates = append(candidates,
			filepath.Join(r, "aquarium", "aquarium", "plugins", "aquarium"),
			filepath.Join(r, "aquarium", "plugins", "aquarium"),
		)
	}
	for _, cand := range candidates {
		if fi, err := os.Stat(filepath.Join(cand, "skills")); err == nil && fi.IsDir() {
			return cleanRealPath(cand)
		}
	}
	return ""
}

func promptMultiWorkspaceRoots(ed *InteractiveEditor, out io.Writer, existingRoots []string, exists bool, tetherHome, userHome string) ([]string, error) {
	if exists && len(existingRoots) > 0 {
		_, _ = io.WriteString(out, "\n[1/5] Workspace Roots (Tab autocompletes directories)\n")
		for idx, r := range existingRoots {
			_, _ = fmt.Fprintf(out, "  current [%d]: %s (%d Git repos)\n", idx+1, r, countDiscoveredGitRepos(r))
		}
		ans, err := ed.ReadLine("  Change workspace_roots? [y/N]: ", false)
		if err != nil {
			return nil, err
		}
		if !parseYesNo(ans, false) {
			return existingRoots, nil
		}
	} else {
		_, _ = io.WriteString(out, "\n[1/5] Workspace Roots (add one or more project directories; press Tab to autocomplete)\n")
	}

	var selected []string
	seen := map[string]struct{}{}
	defaultFirst := ""
	if len(existingRoots) > 0 {
		defaultFirst = existingRoots[0]
	} else {
		defaultFirst = suggestWorkspaceRoot(userHome, tetherHome)
	}

	for {
		var prompt string
		if len(selected) == 0 {
			if defaultFirst != "" {
				prompt = fmt.Sprintf("  Directory #1 [%s]: ", defaultFirst)
			} else {
				prompt = "  Directory #1: "
			}
		} else {
			prompt = fmt.Sprintf("  Directory #%d (leave empty and press Enter to finish): ", len(selected)+1)
		}

		rawAns, err := ed.ReadLine(prompt, true)
		if err != nil {
			return nil, err
		}
		if rawAns == "" {
			if len(selected) == 0 && defaultFirst != "" {
				rawAns = defaultFirst
			} else if len(selected) > 0 {
				break
			} else {
				_, _ = io.WriteString(out, "  ! At least one workspace_roots directory is required.\n")
				continue
			}
		}

		allValid := true
		for _, part := range strings.Split(rawAns, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			safeDir, vErr := validateSafeWorkspaceRoot(part, tetherHome, userHome)
			if vErr != nil {
				_, _ = fmt.Fprintf(out, "  ! %v\n", vErr)
				allValid = false
				break
			}
			if _, dup := seen[safeDir]; !dup {
				seen[safeDir] = struct{}{}
				selected = append(selected, safeDir)
				_, _ = fmt.Fprintf(out, "  + added %s (%d Git repos discovered)\n", safeDir, countDiscoveredGitRepos(safeDir))
			}
		}
		if !allValid {
			continue
		}
	}
	return selected, nil
}

func runInit(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	var (
		autoRestart bool
		noLaunchd   bool
		noFunnel    bool
		jsonMode    bool
	)
	for _, tok := range args {
		switch tok {
		case "--restart":
			autoRestart = true
		case "--no-launchd":
			noLaunchd = true
		case "--no-funnel":
			noFunnel = true
		case "--json":
			jsonMode = true
		default:
			if strings.HasPrefix(tok, "-") {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for init", tok))
			}
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected argument %q for init", tok))
		}
	}
	if jsonMode {
		return usageError(stdout, stderr, true, "`tether init` is an interactive wizard; use `tether config init --json` for non-interactive automation")
	}

	rawMode := false
	isTTY := getenv("TETHER_INIT_ASSUME_TTY") == "1" || getenv("TETHER_INIT_RAW_MODE") == "1"
	var restoreTTY func()
	if f, ok := stdin.(*os.File); ok && isTerminalFile(f) {
		isTTY = true
		if restore, err := makeRawFile(f); err == nil {
			rawMode = true
			restoreTTY = restore
		}
	} else if getenv("TETHER_INIT_RAW_MODE") == "1" {
		rawMode = true
	}
	if restoreTTY != nil {
		defer restoreTTY()
	}

	if !isTTY {
		return usageError(stdout, stderr, false, "interactive terminal (TTY) required for `tether init`; use `tether config init` for non-interactive defaults")
	}

	home, err := config.ResolveHome(getenv, userHomeDir)
	if err != nil {
		return runtimeError(stdout, stderr, false, "HOME_RESOLUTION_FAILED", err.Error())
	}
	userHome := ""
	if userHomeDir != nil {
		userHome, _ = userHomeDir()
	}
	cfgPath := config.ConfigPath(home)
	prevCfg, exists, err := config.Show(home)
	if err != nil {
		return runtimeError(stdout, stderr, false, "CONFIG_INVALID", err.Error())
	}

	ed := NewInteractiveEditor(stdin, stdout, rawMode, userHome)
	ctx := context.Background()

	existingRoots, _ := prevCfg.SplitWorkspaceRoots()
	isConfigured := exists && len(existingRoots) > 0

	_, _ = fmt.Fprintf(stdout, "tether v%s — interactive setup (%s)\n", Version, cfgPath)
	if isConfigured {
		_, _ = io.WriteString(stdout, "Existing config.yaml detected; press Enter at any prompt to keep current settings.\n")
	}

	roots, err := promptMultiWorkspaceRoots(ed, stdout, existingRoots, isConfigured, home, userHome)
	if err != nil {
		if errors.Is(err, ErrInitAborted) {
			_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
			return 1
		}
		return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", err.Error())
	}

	nextCfg := prevCfg
	nextCfg.WorkspaceRoots = strings.Join(roots, ", ")

	// Step 2: Tailscale Funnel port & public_base_url
	funnelSt, _ := daemon.InspectFunnel(ctx, getenv, nil)
	listenPort, _ := daemon.ExtractListenTCPPort(nextCfg.ListenAddr)

	_, _ = io.WriteString(stdout, "\n[2/5] Loopback Bind & Tailscale Funnel Port (443, 8443, or 10000)\n")
	if funnelSt.Available && funnelSt.DNSName != "" {
		_, _ = fmt.Fprintf(stdout, "  detected Tailscale MagicDNS: %s\n", funnelSt.DNSName)
		for _, p := range []int{443, 8443, 10000} {
			if target, used := funnelSt.PortTargets[p]; used {
				modeLabel := "active Tailscale Serve"
				if funnelSt.FunnelEnabled[p] {
					modeLabel = "active Funnel"
				}
				ownerTag := fmt.Sprintf("other local service (protected; clear with `tailscale serve --https=%d off` if stale)", p)
				if target == listenPort {
					ownerTag = "tether"
				}
				_, _ = fmt.Fprintf(stdout, "  %s :%d -> %s (%s)\n", modeLabel, p, funnelSt.RawTargets[p], ownerTag)
			}
		}
	}

	editFunnel := !isConfigured
	if isConfigured {
		curURLDesc := nextCfg.PublicBaseURL
		if strings.TrimSpace(curURLDesc) == "" {
			curURLDesc = "<local-only>"
		}
		_, _ = fmt.Fprintf(stdout, "  current listen_addr: %s | funnel_port: %d | public_base_url: %s\n", nextCfg.ListenAddr, nextCfg.FunnelPort, curURLDesc)
		ans, rErr := ed.ReadLine("  Change Funnel port or public_base_url? [y/N]: ", false)
		if rErr != nil {
			if errors.Is(rErr, ErrInitAborted) {
				_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
				return 1
			}
			return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
		}
		editFunnel = parseYesNo(ans, false)
	}

	if editFunnel {
		for {
			defaultPort := daemon.SuggestAvailableFunnelPort(nextCfg.FunnelPort, listenPort, funnelSt)
			portPrompt := "  Funnel HTTPS port (443, 8443, 10000 — all occupied; free one with `tailscale serve --https=<port> off` first): "
			if defaultPort > 0 {
				portPrompt = fmt.Sprintf("  Funnel HTTPS port (443, 8443, 10000) [%d]: ", defaultPort)
			}
			ans, rErr := ed.ReadLine(portPrompt, false)
			if rErr != nil {
				if errors.Is(rErr, ErrInitAborted) {
					_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
					return 1
				}
				return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
			}
			// Re-inspect live Tailscale table in case the operator cleared a stale Serve/Funnel port in another terminal tab!
			if latestSt, iErr := daemon.InspectFunnel(ctx, getenv, nil); iErr == nil && latestSt.Available {
				funnelSt = latestSt
				defaultPort = daemon.SuggestAvailableFunnelPort(nextCfg.FunnelPort, listenPort, funnelSt)
			}
			chosenPort := defaultPort
			if ans != "" {
				parsed, pErr := strconv.Atoi(ans)
				if pErr != nil || daemon.ValidateFunnelPort(parsed) != nil {
					_, _ = io.WriteString(stdout, "  ! Funnel port must be 443, 8443, or 10000.\n")
					continue
				}
				chosenPort = parsed
			}
			if chosenPort <= 0 {
				_, _ = io.WriteString(stdout, "  ! All Funnel ports (443, 8443, 10000) are currently occupied; run `tailscale serve --https=<port> off` to free an unused port.\n")
				continue
			}
			if funnelSt.Available {
				if existingTarget, used := funnelSt.PortTargets[chosenPort]; used && existingTarget != listenPort {
					_, _ = fmt.Fprintf(stdout, "  ! Port %d is already forwarding to %s; pick an unused port or clear it with `tailscale serve --https=%d off`.\n", chosenPort, funnelSt.RawTargets[chosenPort], chosenPort)
					continue
				}
			}
			nextCfg.FunnelPort = chosenPort
			break
		}

		suggestedURL := daemon.RewritePublicBaseURLPort(nextCfg.PublicBaseURL, funnelSt.DNSName, nextCfg.FunnelPort)
		for {
			urlPrompt := "  Public HTTPS base URL (leave empty for local-only mode): "
			if suggestedURL != "" {
				urlPrompt = fmt.Sprintf("  Public HTTPS base URL [%s]: ", suggestedURL)
			}
			ans, rErr := ed.ReadLine(urlPrompt, false)
			if rErr != nil {
				if errors.Is(rErr, ErrInitAborted) {
					_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
					return 1
				}
				return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
			}
			candURL := ans
			if candURL == "" {
				candURL = suggestedURL
			}
			if candURL == "-" {
				candURL = ""
			}
			testCfg := nextCfg
			testCfg.PublicBaseURL = strings.TrimRight(candURL, "/")
			if vErr := testCfg.Validate(); vErr != nil {
				_, _ = fmt.Fprintf(stdout, "  ! %v\n", vErr)
				continue
			}
			nextCfg.PublicBaseURL = testCfg.PublicBaseURL
			break
		}
	}

	// Step 3: Herdr runtime & multi-session defaults
	_, _ = io.WriteString(stdout, "\n[3/5] Herdr Runtime Defaults\n")
	editHerdr := !isConfigured
	if isConfigured {
		sessDesc := nextCfg.TUISession
		if sessDesc == "" {
			sessDesc = "<multi-session auto-discovery>"
		}
		_, _ = fmt.Fprintf(stdout, "  current default_runtime: %s | tui_session: %s\n", nextCfg.DefaultRuntime, sessDesc)
		ans, rErr := ed.ReadLine("  Change Herdr runtime defaults? [y/N]: ", false)
		if rErr != nil {
			if errors.Is(rErr, ErrInitAborted) {
				_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
				return 1
			}
			return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
		}
		editHerdr = parseYesNo(ans, false)
	}
	if editHerdr {
		for {
			ans, rErr := ed.ReadLine(fmt.Sprintf("  Default runtime (tui or core) [%s]: ", nextCfg.DefaultRuntime), false)
			if rErr != nil {
				if errors.Is(rErr, ErrInitAborted) {
					_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
					return 1
				}
				return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
			}
			if ans == "" {
				break
			}
			if ans != "tui" && ans != "core" {
				_, _ = io.WriteString(stdout, "  ! Expected \"tui\" or \"core\".\n")
				continue
			}
			nextCfg.DefaultRuntime = ans
			break
		}
		for {
			sessPrompt := "  Pinned herdr-tui session (leave empty for multi-session auto-discovery): "
			if nextCfg.TUISession != "" {
				sessPrompt = fmt.Sprintf("  Pinned herdr-tui session (type - to clear for multi-session mode) [%s]: ", nextCfg.TUISession)
			}
			ans, rErr := ed.ReadLine(sessPrompt, false)
			if rErr != nil {
				if errors.Is(rErr, ErrInitAborted) {
					_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
					return 1
				}
				return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
			}
			if ans == "-" {
				nextCfg.TUISession = ""
				break
			}
			if ans == "" {
				break
			}
			testCfg := nextCfg
			testCfg.TUISession = ans
			if vErr := testCfg.Validate(); vErr != nil {
				_, _ = fmt.Fprintf(stdout, "  ! %v\n", vErr)
				continue
			}
			nextCfg.TUISession = ans
			break
		}
	}

	// Step 4: Aquarium plugin root
	_, _ = io.WriteString(stdout, "\n[4/5] Aquarium Plugin Root (Tab autocompletes directories)\n")
	suggestedAq := nextCfg.AquariumPluginRoot
	if suggestedAq == "" {
		suggestedAq = suggestAquariumPluginRoot(roots, userHome)
	}
	editAq := !isConfigured
	if isConfigured {
		aqDesc := nextCfg.AquariumPluginRoot
		if aqDesc == "" {
			aqDesc = "<none>"
		}
		_, _ = fmt.Fprintf(stdout, "  current aquarium_plugin_root: %s\n", aqDesc)
		ans, rErr := ed.ReadLine("  Change aquarium_plugin_root? [y/N]: ", false)
		if rErr != nil {
			if errors.Is(rErr, ErrInitAborted) {
				_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
				return 1
			}
			return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
		}
		editAq = parseYesNo(ans, false)
	}
	if editAq {
		for {
			aqPrompt := "  Aquarium plugin root (optional, Enter to skip): "
			if suggestedAq != "" {
				aqPrompt = fmt.Sprintf("  Aquarium plugin root [%s]: ", suggestedAq)
			}
			ans, rErr := ed.ReadLine(aqPrompt, true)
			if rErr != nil {
				if errors.Is(rErr, ErrInitAborted) {
					_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
					return 1
				}
				return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
			}
			if ans == "-" {
				nextCfg.AquariumPluginRoot = ""
				break
			}
			if ans == "" {
				nextCfg.AquariumPluginRoot = suggestedAq
				break
			}
			expanded := ExpandTildeDir(ans, userHome)
			if !filepath.IsAbs(expanded) {
				_, _ = io.WriteString(stdout, "  ! aquarium_plugin_root must be an absolute path.\n")
				continue
			}
			nextCfg.AquariumPluginRoot = cleanRealPath(expanded)
			break
		}
	}

	// Step 5: OAuth Pairing Password (used during 10-minute `tether oauth pair` window)
	_, _ = io.WriteString(stdout, "\n[5/5] OAuth Pairing Password (used in browser during 10-minute `tether oauth pair` window)\n")
	hasExistingPw := oauth.HasPairingPassword(home)
	editPw := !hasExistingPw
	if hasExistingPw {
		_, _ = io.WriteString(stdout, "  current OAuth pairing password: <configured (PBKDF2-HMAC-SHA256)>\n")
		ans, rErr := ed.ReadLine("  Change OAuth pairing password? [y/N]: ", false)
		if rErr != nil {
			if errors.Is(rErr, ErrInitAborted) {
				_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
				return 1
			}
			return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", rErr.Error())
		}
		editPw = parseYesNo(ans, false)
	}
	var newPairingPassword string
	if editPw {
		pw, pErr := promptPairingPasswordInteractive(ed, stdout)
		if pErr != nil {
			if errors.Is(pErr, ErrInitAborted) {
				_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
				return 1
			}
			return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", pErr.Error())
		}
		newPairingPassword = pw
	}

	if err := nextCfg.Validate(); err != nil {
		return runtimeError(stdout, stderr, false, "CONFIG_INVALID", err.Error())
	}

	configChanged := !exists || prevCfg.FormatFlatYAML() != nextCfg.FormatFlatYAML()
	_, _ = fmt.Fprintf(stdout, "\nProposed %s:\n%s", cfgPath, nextCfg.FormatFlatYAML())
	confirmSave, err := ed.ReadLine("Write configuration? [Y/n]: ", false)
	if err != nil {
		if errors.Is(err, ErrInitAborted) {
			_, _ = io.WriteString(stderr, "tether: init cancelled; no files were modified\n")
			return 1
		}
		return runtimeError(stdout, stderr, false, "INIT_INPUT_FAILED", err.Error())
	}
	if !parseYesNo(confirmSave, true) {
		_, _ = io.WriteString(stdout, "aborted; configuration was not written\n")
		return 0
	}

	if err := config.EnsureHomeDirs(home); err != nil {
		return runtimeError(stdout, stderr, false, "CONFIG_WRITE_FAILED", err.Error())
	}
	if err := config.WriteFileAtomic0600(cfgPath, []byte(nextCfg.FormatFlatYAML())); err != nil {
		return runtimeError(stdout, stderr, false, "CONFIG_WRITE_FAILED", err.Error())
	}
	_, _ = fmt.Fprintf(stdout, "saved %s (mode 0600)\n", cfgPath)

	if newPairingPassword != "" {
		pwRec, pwErr := oauth.SavePairingPassword(home, newPairingPassword, time.Now())
		if pwErr != nil {
			return runtimeError(stdout, stderr, false, "OAUTH_PASSWORD_FAILED", pwErr.Error())
		}
		_, _ = fmt.Fprintf(stdout, "saved OAuth pairing password verifier (%s, %d iterations, mode 0600)\n", pwRec.KDF, pwRec.Iterations)
	}

	curStatus, _ := daemon.ProbeStatus(home, Version)
	_, launchdInstalled := daemon.IsLaunchAgentInstalledForHome(home, getenv, userHomeDir)

	daemonStartedOrRestarted := false
	if !noLaunchd && !launchdInstalled {
		ans, rErr := ed.ReadLine("Install macOS launchd auto-start LaunchAgent (xyz.rootkernel.tether)? [Y/n]: ", false)
		if rErr == nil && parseYesNo(ans, true) {
			plistPath, st, instErr := daemon.InstallLaunchAgent(ctx, home, Version, "", getenv, userHomeDir, nil)
			if instErr != nil {
				_, _ = fmt.Fprintf(stderr, "tether: warning: launchd install failed (%v)\n", instErr)
			} else {
				_, _ = fmt.Fprintf(stdout, "installed LaunchAgent %s (pid=%d, listen=%s)\n", plistPath, st.PID, st.ListenAddr)
				daemonStartedOrRestarted = true
			}
		}
	}

	if !daemonStartedOrRestarted {
		if curStatus.ServiceState == "running" && configChanged {
			doRestart := autoRestart
			if !doRestart {
				ans, rErr := ed.ReadLine("Configuration changed while daemon is running. Restart tether daemon now? [Y/n]: ", false)
				doRestart = rErr == nil && parseYesNo(ans, true)
			}
			if doRestart {
				st, rErr := daemon.RestartManaged(ctx, home, Version, "", "", getenv, userHomeDir, nil)
				if rErr != nil {
					return runtimeError(stdout, stderr, false, "DAEMON_RESTART_FAILED", rErr.Error())
				}
				_, _ = fmt.Fprintf(stdout, "restarted tether daemon (pid=%d, listen=%s)\n", st.PID, st.ListenAddr)
				daemonStartedOrRestarted = true
			}
		} else if curStatus.ServiceState != "running" {
			doStart := autoRestart
			if !doStart {
				ans, rErr := ed.ReadLine("Start tether daemon now? [Y/n]: ", false)
				doStart = rErr == nil && parseYesNo(ans, true)
			}
			if doStart {
				st, _, sErr := daemon.StartManaged(ctx, home, Version, "", "", getenv, userHomeDir, nil)
				if sErr != nil {
					return runtimeError(stdout, stderr, false, "DAEMON_START_FAILED", sErr.Error())
				}
				_, _ = fmt.Fprintf(stdout, "started tether daemon (pid=%d, listen=%s)\n", st.PID, st.ListenAddr)
				daemonStartedOrRestarted = true
			}
		}
	}

	if !noFunnel && strings.TrimSpace(nextCfg.PublicBaseURL) != "" {
		lp, lpErr := daemon.ExtractListenTCPPort(nextCfg.ListenAddr)
		if lpErr == nil {
			rep, fErr := daemon.SyncFunnel(ctx, nextCfg.FunnelPort, lp, getenv, nil)
			if fErr != nil {
				_, _ = fmt.Fprintf(stderr, "tether: warning: Tailscale Funnel sync failed (%v)\n", fErr)
			} else {
				_, _ = fmt.Fprintf(stdout, "synced Tailscale Funnel --https=%d -> 127.0.0.1:%d (%s/mcp)\n", rep.FunnelPort, rep.ListenPort, nextCfg.PublicBaseURL)
			}
		}
	}

	return 0
}
