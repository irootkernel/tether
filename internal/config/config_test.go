package config_test

import (
	"errors"
	"os"
	"path/filepath"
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
		env := map[string]string{
			"TETHER_HOME":      "/tmp/tt-override",
			"ROOT_KERNEL_HOME": "/tmp/custom-ignored",
		}
		got, err := config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
			return "/Users/demo", nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal("/tmp/tt-override"))

		delete(env, "TETHER_HOME")
		got, err = config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
			return "/Users/demo", nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal("/tmp/custom-ignored/tether"))

		delete(env, "ROOT_KERNEL_HOME")
		got, err = config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
			return "/Users/demo", nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal("/Users/demo/.root-kernel/tether"))

		_, n, err := config.ValidateSocketBudget(got)
		Expect(err).NotTo(HaveOccurred())
		Expect(n).To(BeNumerically("<=", config.MaxSocketPathBytes))

		tooLong := "/" + strings.Repeat("a", 95)
		_, _, err = config.ValidateSocketBudget(tooLong)
		Expect(err).To(HaveOccurred())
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

		valid := strings.Join([]string{
			"# Tether config",
			`listen_addr: "[::1]:47502"`,
			`funnel_port: 10000`,
			`public_base_url: "` + httpsOrigin + `"`,
			`workspace_roots: "/Users/demo/Projects, /tmp/work"`,
			`default_runtime: "core"`,
			`tui_session: "main_dev"`,
			`aquarium_plugin_root: "/Users/demo/.gemini/config/plugins/aquarium"`,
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
		Expect(roots).To(Equal([]string{"/Users/demo/Projects", "/tmp/work"}))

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
		Expect(homeInfo.Mode().Perm()).To(Equal(os.FileMode(0o700)))
		cfgInfo, err := os.Lstat(config.ConfigPath(home))
		Expect(err).NotTo(HaveOccurred())
		Expect(cfgInfo.Mode().Perm()).To(Equal(os.FileMode(0o600)))

		custom := strings.Replace(cfg.FormatFlatYAML(), "funnel_port: 8443", "funnel_port: 10000", 1)
		Expect(os.WriteFile(config.ConfigPath(home), []byte(custom), 0o600)).To(Succeed())
		loaded, exists, err := config.Show(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(exists).To(BeTrue())
		Expect(loaded.FunnelPort).To(Equal(10000))

		resetCfg, err := config.Reset(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(resetCfg.FunnelPort).To(Equal(8443))

		Expect(os.Chmod(config.ConfigPath(home), 0o644)).To(Succeed())
		_, _, err = config.Show(home)
		Expect(err).To(HaveOccurred())
	})
})
