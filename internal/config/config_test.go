package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
)

func TestConfig(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal Config Suite")
}

func shortTempHome() string {
	dir, err := os.MkdirTemp(config.ShortTempDir(), "tt-cfg-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "home")
}

var _ = Describe("Config resolution, flat YAML validation, and permission guards", func() {
	It("resolves home precedence and enforces the 103-byte macOS UDS socket budget", func() {
		ttOverride := "/tmp/tt-override"
		rkCustom := "/tmp/custom-ignored"
		userHome := "/Users/demo"
		if runtime.GOOS == "windows" {
			ttOverride = `C:\tmp\tt-override`
			rkCustom = `C:\tmp\custom-ignored`
			userHome = `C:\Users\demo`
		}
		env := map[string]string{
			"TETHER_HOME":      ttOverride,
			"ROOT_KERNEL_HOME": rkCustom,
		}
		got, err := config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
			return userHome, nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(filepath.Clean(ttOverride)))

		delete(env, "TETHER_HOME")
		got, err = config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
			return userHome, nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(filepath.Join(rkCustom, "tether")))

		delete(env, "ROOT_KERNEL_HOME")
		got, err = config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
			return userHome, nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(filepath.Join(userHome, ".root-kernel", "tether")))

		_, n, err := config.ValidateSocketBudget(got)
		Expect(err).NotTo(HaveOccurred())
		if runtime.GOOS != "windows" {
			Expect(n).To(BeNumerically("<=", config.MaxSocketPathBytes))

			tooLong := "/" + strings.Repeat("a", 95)
			_, _, err = config.ValidateSocketBudget(tooLong)
			Expect(err).To(HaveOccurred())
		}
	})

	It("rejects non-loopback binds and invalid flat YAML while normalizing valid settings", func() {
		httpScheme := "http" + "://127.0.0.1:8443"
		httpsOrigin := "https" + "://127.0.0.1:10000/"
		httpsTrimmed := "https" + "://127.0.0.1:10000"

		badInputs := []struct {
			name string
			yaml string
		}{
			{"wildcard_ipv4", `listen_addr: "0.0.0.0:47502"`},
			{"wildcard_ipv6", `listen_addr: "[::]:47502"`},
			{"lan_ip", `listen_addr: "192.168.1.10:47502"`},
			{"dns_hostname", `listen_addr: "localhost:47502"`},
			{"nested_block", "server:\n  listen_addr: \"127.0.0.1:47502\"\n"},
			{"duplicate_key", "funnel_port: 8443\nfunnel_port: 443\n"},
			{"unknown_key", "bogus_field: 1\n"},
			{"bad_funnel_port", "funnel_port: 8080\n"},
			{"http_public_url", `public_base_url: "` + httpScheme + `"`},
			{"relative_workspace", `workspace_roots: "relative/dir"`},
			{"duplicate_legacy_key", "default_runtime: \"tui\"\ndefault_runtime: \"core\"\n"},
			{"bad_legacy_scalar", "tui_session: [invalid]\n"},
		}

		for _, tc := range badInputs {
			_, err := config.ParseFlatYAML([]byte(tc.yaml))
			Expect(err).To(HaveOccurred(), "case %s (%q) unexpectedly succeeded", tc.name, tc.yaml)
		}

		wsRoot1 := "/Users/demo/Projects"
		wsRoot2 := "/tmp/work"
		aqRoot := "/Users/demo/.gemini/config/plugins/aquarium"
		if runtime.GOOS == "windows" {
			wsRoot1 = `C:\Users\demo\Projects`
			wsRoot2 = `C:\tmp\work`
			aqRoot = `C:\Users\demo\.gemini\config\plugins\aquarium`
		}

		valid := strings.Join([]string{
			"# Tether config",
			`listen_addr: "[::1]:47502"`,
			`funnel_port: 10000`,
			`public_base_url: "` + httpsOrigin + `"`,
			`workspace_roots: ` + strconv.Quote(wsRoot1+", "+wsRoot2),
			`default_runtime: "core"`,
			`tui_session: "main_dev"`,
			`aquarium_plugin_root: ` + strconv.Quote(aqRoot),
			`scrollback_lines: 1000`,
			`audit_retention_days: 30`,
		}, "\n") + "\n"

		cfg, err := config.ParseFlatYAML([]byte(valid))
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.PublicBaseURL).To(Equal(httpsTrimmed))
		Expect(cfg.FormatFlatYAML()).NotTo(ContainSubstring("default_runtime"))
		Expect(cfg.FormatFlatYAML()).NotTo(ContainSubstring("tui_session"))
		roots, err := cfg.SplitWorkspaceRoots()
		Expect(err).NotTo(HaveOccurred())
		Expect(roots).To(Equal([]string{wsRoot1, wsRoot2}))

		// Legacy keys are accepted and ignored even with arbitrary scalar values (e.g. "tui" or "tmux").
		legacy, err := config.ParseFlatYAML([]byte("default_runtime: \"tui\"\ntui_session: \"work-alpha\"\nfunnel_port: 10000\n"))
		Expect(err).NotTo(HaveOccurred())
		Expect(legacy.FunnelPort).To(Equal(10000))
		Expect(legacy.FormatFlatYAML()).NotTo(ContainSubstring("default_runtime"))
		Expect(legacy.FormatFlatYAML()).NotTo(ContainSubstring("tui_session"))
	})

	It("keeps Show zero-write on absent homes and enforces 0700/0600 modes across Init and Reset", func() {
		home := shortTempHome()

		cfg, exists, err := config.Show(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(exists).To(BeFalse())
		Expect(cfg).To(Equal(config.Default()))
		_, statErr := os.Lstat(home)
		Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())

		_, err = config.Init(home)
		Expect(err).NotTo(HaveOccurred())
		_, err = config.Init(home)
		Expect(errors.Is(err, config.ErrConfigAlreadyExists)).To(BeTrue())

		homeInfo, err := os.Lstat(home)
		Expect(err).NotTo(HaveOccurred())
		cfgInfo, err := os.Lstat(config.ConfigPath(home))
		Expect(err).NotTo(HaveOccurred())
		if runtime.GOOS != "windows" {
			Expect(homeInfo.Mode().Perm()).To(Equal(os.FileMode(0o700)))
			Expect(cfgInfo.Mode().Perm()).To(Equal(os.FileMode(0o600)))
		} else {
			Expect(config.VerifyHomeReadOnly(home)).To(Succeed())
		}

		custom := strings.Replace(cfg.FormatFlatYAML(), "funnel_port: 8443", "funnel_port: 10000", 1)
		Expect(config.WriteFileAtomic0600(config.ConfigPath(home), []byte(custom))).To(Succeed())
		loaded, exists, err := config.Show(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(exists).To(BeTrue())
		Expect(loaded.FunnelPort).To(Equal(10000))

		resetCfg, err := config.Reset(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(resetCfg.FunnelPort).To(Equal(8443))

		if runtime.GOOS != "windows" {
			Expect(os.Chmod(config.ConfigPath(home), 0o644)).To(Succeed())
			_, _, err = config.Show(home)
			Expect(err).To(HaveOccurred())
		}
	})
})
