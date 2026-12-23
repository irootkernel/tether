package integration_test

import (
	"context"
	"encoding/json"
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
	tuiOut, err := mgr1.HandleOpen(ctx, json.RawMessage(`{"workspace":"tether","workspace_id":"ws-dev","name":"tui-worker","command":"make test"}`))
	if err != nil {
		t.Fatalf("HandleOpen tui failed: %v", err)
	}
	tuiPane := tuiOut.(herdr.PaneInfo)

	coreOut, err := mgr1.HandleOpen(ctx, json.RawMessage(`{"runtime":"core","workspace":"tether","name":"core-worker","command":"make build"}`))
	if err != nil {
		t.Fatalf("HandleOpen core failed: %v", err)
	}
	coreTerm := coreOut.(herdr.PaneInfo)

	// 2. Simulate daemon restart by creating a brand-new herdr.Manager over the same <TETHER_HOME>; both panes survive!
	mgr2 := herdr.NewManager(home, wsMgr, getenv, nil, nil)

	if _, err := mgr2.HandleSend(ctx, json.RawMessage(`{"target":"`+tuiPane.Target+`","input":"git status","wait":true}`)); err != nil {
		t.Fatalf("tui HandleSend after restart failed: %v", err)
	}
	if _, err := mgr2.HandleSend(ctx, json.RawMessage(`{"runtime":"core","target":"`+coreTerm.Target+`","input":"go test ./...","wait":true}`)); err != nil {
		t.Fatalf("core HandleSend after restart failed: %v", err)
	}

	readCore, err := mgr2.HandleRead(ctx, json.RawMessage(`{"runtime":"core","target":"`+coreTerm.Target+`"}`))
	if err != nil {
		t.Fatalf("core HandleRead failed: %v", err)
	}
	if readCore.(herdr.ReadResult).OSC7501 != "running" {
		t.Fatalf("expected OSC 7501 status projected on core read: %#v", readCore)
	}

	if _, err := mgr2.HandleClose(ctx, json.RawMessage(`{"target":"`+tuiPane.Target+`"}`)); err != nil {
		t.Fatalf("tui HandleClose failed: %v", err)
	}
	if _, err := mgr2.HandleClose(ctx, json.RawMessage(`{"runtime":"core","target":"`+coreTerm.Target+`"}`)); err != nil {
		t.Fatalf("core HandleClose failed: %v", err)
	}
}
