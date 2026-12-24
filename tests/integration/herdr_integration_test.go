package integration_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/herdr"
	"tether/internal/workspace"
)

func TestMultiSessionHerdrTUI095AndCore0120AgainstCompiledFakeBinariesAcrossRestarts(t *testing.T) {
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
	t.Setenv("FAKE_HERDR_SESSIONS", "rk-aquarium,rk-product")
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

	// 1. Omitting runtime+session when rk-aquarium, rk-product, and core:default are all active fails closed with HERDR_SESSION_REQUIRED.
	if _, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether"}); err == nil {
		t.Fatalf("expected HERDR_SESSION_REQUIRED when multiple environments are active")
	} else if de, ok := domain.AsError(err); !ok || de.Code != "HERDR_SESSION_REQUIRED" {
		t.Fatalf("expected HERDR_SESSION_REQUIRED, got %v", err)
	}

	// 2. Open w1:p1 in rk-aquarium (workspace create --no-focus), then open a second pane for tether in rk-aquarium (matches w1 -> tab create --workspace w1 --no-focus).
	aqPane1, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
		Runtime:   "tui",
		Session:   "rk-aquarium",
		Workspace: "tether",
		Name:      "aq-worker-1",
		Command:   "make test",
	})
	if err != nil {
		t.Fatalf("OpenPane rk-aquarium #1 failed: %v", err)
	}
	if aqPane1.Target != "w1:p1" || aqPane1.WorkspaceID != "w1" {
		t.Fatalf("expected w1:p1 in new workspace w1, got %#v", aqPane1)
	}

	aqPane2, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
		Runtime:   "tui",
		Session:   "rk-aquarium",
		Workspace: "tether",
		Name:      "aq-worker-2",
	})
	if err != nil {
		t.Fatalf("OpenPane rk-aquarium #2 failed: %v", err)
	}
	if aqPane2.WorkspaceID != "w1" || aqPane2.Target != "w1:p2" {
		t.Fatalf("expected second pane in matching-cwd workspace w1 (w1:p2), got %#v", aqPane2)
	}

	// 3. Open w1:p1 in rk-product (identical pane_id w1:p1 in a separate TUI session!) and t1 in Herdr Desktop core:default.
	prodPane, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
		Runtime:   "tui",
		Session:   "rk-product",
		Workspace: "tether",
		Name:      "prod-worker",
		Command:   "git status",
	})
	if err != nil || prodPane.Target != "w1:p1" {
		t.Fatalf("expected colliding w1:p1 in rk-product, got %#v (err=%v)", prodPane, err)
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

	// 4. Unified ListPanes (`runtime` omitted -> "all") returns all 3 sessions and all 4 panes.
	unified, err := mgr1.ListPanes(ctx, herdr.ListPanesInput{})
	if err != nil {
		t.Fatalf("unified ListPanes failed: %v", err)
	}
	if unified.Runtime != "all" || len(unified.Sessions) != 3 || len(unified.Panes) != 4 {
		t.Fatalf("expected 3 sessions and 4 panes in unified list, got %#v", unified)
	}

	// 5. Simulate daemon restart over the same <TETHER_HOME>; close rk-aquarium/w1:p1 and verify rk-product/w1:p1 remains owned and writable!
	mgr2 := herdr.NewManager(home, wsMgr, getenv, nil, nil)

	if _, err := mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "tui", Session: "rk-aquarium", Target: aqPane1.Target}); err != nil {
		t.Fatalf("close rk-aquarium/w1:p1 failed: %v", err)
	}
	if _, err := mgr2.SendPane(ctx, herdr.SendPaneInput{Runtime: "tui", Session: "rk-product", Target: prodPane.Target, Input: "line 1\nline 2", Wait: true}); err != nil {
		t.Fatalf("rk-product/w1:p1 must remain owned after closing rk-aquarium/w1:p1: %v", err)
	}
	if _, err := mgr2.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: coreTerm.Target, Input: "go test ./...", Wait: true}); err != nil {
		t.Fatalf("core SendPane after restart failed: %v", err)
	}

	readCore, err := mgr2.ReadPane(ctx, herdr.ReadPaneInput{Runtime: "core", Target: coreTerm.Target})
	if err != nil || readCore.OSC7501 != "running" {
		t.Fatalf("expected OSC 7501 status projected on core read: %#v (err=%v)", readCore, err)
	}

	if _, err := mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "tui", Session: "rk-aquarium", Target: aqPane2.Target}); err != nil {
		t.Fatalf("close rk-aquarium/w1:p2 failed: %v", err)
	}
	if _, err := mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "tui", Session: "rk-product", Target: prodPane.Target}); err != nil {
		t.Fatalf("close rk-product/w1:p1 failed: %v", err)
	}
	if _, err := mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "core", Target: coreTerm.Target}); err != nil {
		t.Fatalf("core ClosePane failed: %v", err)
	}
}
