//go:build darwin

package daemon_test

import (
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/daemon"
)

var _ = Describe("macOS launchd LaunchAgent plist generation and isolation", func() {
	It("renders login/mise PATH entries and isolates LaunchAgent matching per TETHER_HOME", func() {
		launchDir := GinkgoT().TempDir()
		homeA := filepath.Join(GinkgoT().TempDir(), "tether-a")
		homeB := filepath.Join(GinkgoT().TempDir(), "tether-b")
		userHome := "/Users/demo"

		plistBytes := daemon.BuildLaunchAgentPlist("/Users/demo/.local/bin/tether", homeA, userHome)
		plistStr := string(plistBytes)
		Expect(plistStr).To(ContainSubstring("<string>xyz.rootkernel.tether</string>"))
		Expect(plistStr).To(ContainSubstring("/Users/demo/.local/share/mise/shims:/Users/demo/.local/bin:/Users/demo/go/bin:/opt/homebrew/bin"))
		Expect(plistStr).To(ContainSubstring("<key>KeepAlive</key>\n  <true/>"))

		plistPath := filepath.Join(launchDir, daemon.LaunchAgentPlistFilename)
		Expect(os.WriteFile(plistPath, plistBytes, 0o644)).To(Succeed())

		getenv := func(k string) string {
			if k == "TETHER_LAUNCHAGENTS_DIR" {
				return launchDir
			}
			return ""
		}
		uhFn := func() (string, error) { return userHome, nil }

		_, ok := daemon.IsLaunchAgentInstalledForHome(homeA, getenv, uhFn)
		Expect(ok).To(BeTrue())
		_, ok = daemon.IsLaunchAgentInstalledForHome(homeB, getenv, uhFn)
		Expect(ok).To(BeFalse())
	})
})
