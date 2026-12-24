package integration_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"tether/internal/config"
	"tether/internal/herdr"
	"tether/internal/workspace"
)

func TestDualHerdrTUIAndCoreAgainstCompiledFakeBinariesAcrossRestarts(t *testing.T) {
	home := newShortHome(t)
	wsRoot := filepath.Join(filepath.Dir(home), "ws")
	repoDir := filepath.Join(wsRoot, "tether")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	_ = os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)

	herdrState := filepath.Join(filepath.Dir(home), "fake-herdr-state.json")
	hcState := filepath.Join(filepath.Dir(home), "fake-hc-state.json")
	t.Setenv("FAKE_HERDR_STATE", herdrState)
	t.Setenv("FAKE_HC_STATE", hcState)
	t.Setenv("HERDR_PANE_ID", "must-be-scrubbed")
	t.Setenv("AQUARIUM_CONTEXT", "must-be-scrubbed")

	loadCfg := func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		return cfg, nil
	}
	wsMgr := workspace.NewManager(loadCfg, nil, nil)
	getenv := func(k string) string {
		switch k {
		case "TETHER_HERDR_BIN":
			return fakeHerdrBin
		case "TETHER_HC_BIN":
			return fakeHCBin
		default:
			return ""
		}
	}

	mgr1 := herdr.NewManager(home, wsMgr, getenv, nil, nil)
	ctx := context.Background()

	// 1. Open a tui pane (default runtime) and a core terminal.
	tuiPane, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
		Workspace:   "tether",
		WorkspaceID: "ws-dev",
		Name:        "tui-worker",
		Command:     "make test",
	})
	if err != nil {
		t.Fatalf("OpenPane tui failed: %v", err)
	}

	coreTerm, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
		Runtime:   "core",
		Workspace: "tether",
		Name:      "core-worker",
		Command:   "make build",
	})
	if err != nil {
		t.Fatalf("OpenPane core failed: %v", err)
	}

	// 2. Simulate daemon restart by creating a brand-new herdr.Manager over the same <TETHER_HOME>; both panes survive!
	mgr2 := herdr.NewManager(home, wsMgr, getenv, nil, nil)

	if _, err := mgr2.SendPane(ctx, herdr.SendPaneInput{Target: tuiPane.Target, Input: "git status", Wait: true}); err != nil {
		t.Fatalf("tui SendPane after restart failed: %v", err)
	}
	if _, err := mgr2.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: coreTerm.Target, Input: "go test ./...", Wait: true}); err != nil {
		t.Fatalf("core SendPane after restart failed: %v", err)
	}

	readCore, err := mgr2.ReadPane(ctx, herdr.ReadPaneInput{Runtime: "core", Target: coreTerm.Target})
	if err != nil {
		t.Fatalf("core ReadPane failed: %v", err)
	}
	if readCore.OSC7501 != "running" {
		t.Fatalf("expected OSC 7501 status projected on core read: %#v", readCore)
	}

	if _, err := mgr2.ClosePane(ctx, herdr.ClosePaneInput{Target: tuiPane.Target}); err != nil {
		t.Fatalf("tui ClosePane failed: %v", err)
	}
	if _, err := mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "core", Target: coreTerm.Target}); err != nil {
		t.Fatalf("core ClosePane failed: %v", err)
	}
}
