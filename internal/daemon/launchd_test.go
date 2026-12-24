package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tether/internal/daemon"
)

func TestLaunchAgentPlistLoginPathAndPerHomeIsolation(t *testing.T) {
	t.Parallel()

	launchDir := t.TempDir()
	homeA := filepath.Join(t.TempDir(), "tether-a")
	homeB := filepath.Join(t.TempDir(), "tether-b")
	userHome := "/Users/demo"

	plistBytes := daemon.BuildLaunchAgentPlist("/Users/demo/.local/bin/tether", homeA, userHome)
	plistStr := string(plistBytes)
	if !strings.Contains(plistStr, "<string>xyz.rootkernel.tether</string>") ||
		!strings.Contains(plistStr, "/Users/demo/.local/share/mise/shims:/Users/demo/.local/bin:/opt/homebrew/bin") ||
		!strings.Contains(plistStr, "<key>KeepAlive</key>\n  <true/>") {
		t.Fatalf("unexpected plist XML:\n%s", plistStr)
	}

	plistPath := filepath.Join(launchDir, daemon.LaunchAgentPlistFilename)
	if err := os.WriteFile(plistPath, plistBytes, 0o644); err != nil {
		t.Fatalf("write plist: %v", err)
	}

	getenv := func(k string) string {
		if k == "TETHER_LAUNCHAGENTS_DIR" {
			return launchDir
		}
		return ""
	}
	uhFn := func() (string, error) { return userHome, nil }

	if _, ok := daemon.IsLaunchAgentInstalledForHome(homeA, getenv, uhFn); !ok {
		t.Fatalf("expected LaunchAgent recognized as installed for homeA")
	}
	if _, ok := daemon.IsLaunchAgentInstalledForHome(homeB, getenv, uhFn); ok {
		t.Fatalf("LaunchAgent for homeA must NOT match isolated test homeB")
	}
}
