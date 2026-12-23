package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tether/internal/config"
)

func shortTempHome(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "tt-cfg-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "home")
}

func TestResolveHomePrecedenceAndSocketBudget(t *testing.T) {
	t.Parallel()

	env := map[string]string{
		"TETHER_HOME":      "/tmp/tt-override",
		"ROOT_KERNEL_HOME": "/tmp/rk-ignored",
	}
	got, err := config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
		return "/Users/demo", nil
	})
	if err != nil || got != "/tmp/tt-override" {
		t.Fatalf("expected TETHER_HOME override, got %q (err=%v)", got, err)
	}

	delete(env, "TETHER_HOME")
	got, err = config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
		return "/Users/demo", nil
	})
	if err != nil || got != "/tmp/rk-ignored/tether" {
		t.Fatalf("expected ROOT_KERNEL_HOME/tether, got %q (err=%v)", got, err)
	}

	delete(env, "ROOT_KERNEL_HOME")
	got, err = config.ResolveHome(func(k string) string { return env[k] }, func() (string, error) {
		return "/Users/demo", nil
	})
	if err != nil || got != "/Users/demo/.root-kernel/tether" {
		t.Fatalf("expected default ~/.root-kernel/tether, got %q (err=%v)", got, err)
	}

	if _, n, err := config.ValidateSocketBudget(got); err != nil || n > config.MaxSocketPathBytes {
		t.Fatalf("default socket path failed budget (%d bytes): %v", n, err)
	}

	tooLong := "/" + strings.Repeat("a", 95)
	if _, _, err := config.ValidateSocketBudget(tooLong); err == nil {
		t.Fatalf("expected > 103-byte socket path to fail validation")
	}
}

func TestFlatYAMLValidationAndLoopbackFence(t *testing.T) {
	t.Parallel()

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
		{"bad_runtime", `default_runtime: "tmux"`},
	}

	for _, tc := range badInputs {
		if _, err := config.ParseFlatYAML([]byte(tc.yaml)); err == nil {
			t.Fatalf("case %s (%q) unexpectedly succeeded", tc.name, tc.yaml)
		}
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
	if err != nil {
		t.Fatalf("ParseFlatYAML valid config failed: %v", err)
	}
	if cfg.PublicBaseURL != httpsTrimmed {
		t.Fatalf("expected trailing slash trimmed on public_base_url, got %q", cfg.PublicBaseURL)
	}
	roots, err := cfg.SplitWorkspaceRoots()
	if err != nil || len(roots) != 2 || roots[0] != "/Users/demo/Projects" || roots[1] != "/tmp/work" {
		t.Fatalf("unexpected workspace roots: %#v (err=%v)", roots, err)
	}
}

func TestShowZeroWriteInitAndResetLifecycle(t *testing.T) {
	t.Parallel()

	home := shortTempHome(t)

	// Show in non-existent home performs zero filesystem writes.
	cfg, exists, err := config.Show(home)
	if err != nil {
		t.Fatalf("Show on empty home failed: %v", err)
	}
	if exists || cfg != config.Default() {
		t.Fatalf("expected default non-existent config, got exists=%v cfg=%#v", exists, cfg)
	}
	if _, statErr := os.Lstat(home); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("Show must not create home directory; statErr=%v", statErr)
	}

	// Init creates 0700 home and 0600 config.yaml, and rejects second Init.
	if _, err := config.Init(home); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if _, err := config.Init(home); !errors.Is(err, config.ErrConfigAlreadyExists) {
		t.Fatalf("second Init must fail with ErrConfigAlreadyExists, got %v", err)
	}

	homeInfo, err := os.Lstat(home)
	if err != nil || homeInfo.Mode().Perm() != 0o700 {
		t.Fatalf("expected 0700 home dir, got %v (err=%v)", homeInfo, err)
	}
	cfgInfo, err := os.Lstat(config.ConfigPath(home))
	if err != nil || cfgInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 config.yaml, got %v (err=%v)", cfgInfo, err)
	}

	// Mutate config.yaml, verify Show reads it, then Reset restores defaults.
	custom := strings.Replace(cfg.FormatFlatYAML(), "funnel_port: 8443", "funnel_port: 10000", 1)
	if err := os.WriteFile(config.ConfigPath(home), []byte(custom), 0o600); err != nil {
		t.Fatalf("write custom config: %v", err)
	}
	loaded, exists, err := config.Show(home)
	if err != nil || !exists || loaded.FunnelPort != 10000 {
		t.Fatalf("Show after edit mismatch: exists=%v funnel=%d err=%v", exists, loaded.FunnelPort, err)
	}

	resetCfg, err := config.Reset(home)
	if err != nil || resetCfg.FunnelPort != 8443 {
		t.Fatalf("Reset failed: cfg=%#v err=%v", resetCfg, err)
	}

	// Permission drift (0644) must fail VerifyHomeReadOnly / Show closed.
	if err := os.Chmod(config.ConfigPath(home), 0o644); err != nil {
		t.Fatalf("chmod 0644: %v", err)
	}
	if _, _, err := config.Show(home); err == nil {
		t.Fatalf("expected Show to reject world-readable config.yaml")
	}
}
