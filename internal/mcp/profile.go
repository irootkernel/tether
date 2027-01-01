package mcp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ProfileMode identifies which Tether MCP tool surface and host instructions are advertised.
type ProfileMode string

const (
	// ProfileAquarium advertises the full 12-tool catalog including aquarium_load and Sorage/Aquarium workflows.
	ProfileAquarium ProfileMode = "aquarium"
	// ProfileStandalone advertises the 11-tool Pure Herdr and host-bridge catalog with zero Aquarium/Sorage tokens.
	ProfileStandalone ProfileMode = "standalone"
)

// HostProfile captures the deterministic target OS, host shell label, and MCP profile mode.
type HostProfile struct {
	GOOS       string
	ShellLabel string
	Mode       ProfileMode
}

func defaultHostProfile() HostProfile {
	return HostProfile{
		GOOS:       "darwin",
		ShellLabel: "/bin/zsh -lc",
		Mode:       ProfileAquarium,
	}
}

func normalizeHostProfile(p HostProfile) HostProfile {
	goos := strings.TrimSpace(p.GOOS)
	if goos == "" {
		goos = "darwin"
	}
	shellLabel := strings.TrimSpace(p.ShellLabel)
	if shellLabel == "" {
		if goos == "windows" {
			shellLabel = "PowerShell (pwsh)"
		} else {
			shellLabel = "/bin/zsh -lc"
		}
	}
	mode := p.Mode
	if mode != ProfileStandalone && mode != ProfileAquarium {
		mode = ProfileAquarium
	}
	return HostProfile{
		GOOS:       goos,
		ShellLabel: shellLabel,
		Mode:       mode,
	}
}

// ResolveHostProfile deterministically resolves the host OS, shell label, and MCP profile mode.
//
// Safeguard 1 (Unmounted Volume Protection): a non-empty aquariumPluginRoot unconditionally selects
// ProfileAquarium without calling os.Stat, preserving the 12-tool schema if an external volume is not yet mounted.
func ResolveHostProfile(goos, aquariumPluginRoot string, getenv func(string) string, userHomeDir func() (string, error)) HostProfile {
	targetOS := strings.TrimSpace(goos)
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	shellLabel := "/bin/zsh -lc"
	if targetOS == "windows" {
		shellLabel = "PowerShell (pwsh)"
	}

	// Safeguard 1: explicit aquarium_plugin_root always selects Aquarium with zero os.Stat calls.
	if strings.TrimSpace(aquariumPluginRoot) != "" {
		return HostProfile{
			GOOS:       targetOS,
			ShellLabel: shellLabel,
			Mode:       ProfileAquarium,
		}
	}

	if getenv != nil && strings.TrimSpace(getenv("TETHER_IGNORE_LOCAL_CONFIG")) == "1" {
		return HostProfile{
			GOOS:       targetOS,
			ShellLabel: shellLabel,
			Mode:       ProfileStandalone,
		}
	}

	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}
	if uh, err := userHomeDir(); err == nil && strings.TrimSpace(uh) != "" {
		defaultPluginDir := filepath.Join(uh, ".gemini", "config", "plugins", "aquarium")
		if info, statErr := os.Stat(defaultPluginDir); statErr == nil && info.IsDir() {
			return HostProfile{
				GOOS:       targetOS,
				ShellLabel: shellLabel,
				Mode:       ProfileAquarium,
			}
		}
	}

	return HostProfile{
		GOOS:       targetOS,
		ShellLabel: shellLabel,
		Mode:       ProfileStandalone,
	}
}

// ServerTitleForProfile returns the MCP serverInfo.title tailored to the resolved HostProfile.
func ServerTitleForProfile(p HostProfile) string {
	norm := normalizeHostProfile(p)
	isWindows := norm.GOOS == "windows"
	if norm.Mode == ProfileStandalone {
		if isWindows {
			return "Tether Windows Host, Herdr, and Room Bridge"
		}
		return "Tether Mac Host, Herdr, and Room Bridge"
	}
	if isWindows {
		return "Tether Windows Host, Herdr, Aquarium, Sorage, and Room Bridge"
	}
	return ServerTitle
}

// ServerInstructionsForProfile returns the <= 400-rune ASCII period-free MCP instructions for the resolved HostProfile.
func ServerInstructionsForProfile(p HostProfile) string {
	norm := normalizeHostProfile(p)
	isWindows := norm.GOOS == "windows"
	if norm.Mode == ProfileStandalone {
		if isWindows {
			return `Tether bridges Gemini to this Windows host: local Git repos/files/commits/tests via PowerShell (pwsh) (workspace_list, fs_read, fs_edit, term_exec); Pure Herdr delegation (herdr-core/hc, Herdr Desktop: herdr_open [C] co-<id>, herdr_send wait=true, herdr_read OSC 7501, herdr_close for agy, claude, codex, zcode); live Rendezvous rooms (room_turn, room_wait).`
		}
		return `Tether bridges Gemini to this macOS host: local Git repos/files/commits/tests via /bin/zsh -lc (workspace_list, fs_read, fs_edit, term_exec); Pure Herdr delegation (herdr-core/hc, Herdr Desktop: herdr_open [C] co-<id>, herdr_send wait=true, herdr_read OSC 7501, herdr_close for agy, claude, codex, zcode); live Rendezvous rooms (room_turn, room_wait).`
	}
	if isWindows {
		return `Tether bridges Gemini to this Windows host: Git repos/files/PowerShell (pwsh)/commits/tests (workspace_list, fs_read, fs_edit, term_exec); Herdr (herdr-core/hc, Herdr Desktop, agy, claude, codex, zcode); Aquarium skills/CLIs (aquarium_load, task-commit, gaori, mulgae, tide, seachart, sanho, podway, airlock, gul); Sorage (workspace="architect", sorage); Rendezvous rooms (room_turn, room_wait).`
	}
	return ServerInstructions
}
