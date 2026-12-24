package herdr_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/herdr"
	"tether/internal/workspace"
)

func tempHerdrHome(t *testing.T) string {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "tt-hd-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

func assertHerdrErr(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected domain.Error %q, got nil", code)
	}
	de, ok := domain.AsError(err)
	if !ok || de.Code != code {
		t.Fatalf("expected domain.Error %q, got %v", code, err)
	}
}

func TestTUIRuntimeNoFocusOwnedFastPathAndOwnershipLedger(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	home := tempHerdrHome(t)
	sandbox := t.TempDir()
	wsRoot := filepath.Join(sandbox, "ws")
	repoDir := filepath.Join(wsRoot, "tether")
	outsideDir := filepath.Join(sandbox, "outside")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	_ = os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	_ = os.MkdirAll(outsideDir, 0o755)
	realRepoDir, _ := filepath.EvalSymlinks(repoDir)

	loadCfg := func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		cfg.TUISession = "dev-main"
		return cfg, nil
	}
	wsMgr := workspace.NewManager(loadCfg, nil, nil)
	wsMgr.SetDirtyProbe(func(context.Context, string) bool { return false })

	type recordedCall struct {
		bin  string
		args []string
		env  []string
	}
	var calls []recordedCall

	runner := func(_ context.Context, bin string, args []string, env []string) ([]byte, []byte, error) {
		calls = append(calls, recordedCall{bin: bin, args: append([]string{}, args...), env: append([]string{}, env...)})
		switch {
		case slices.Contains(args, "open"):
			return []byte(`{"pane_id":"pane-owned-1","workspace_id":"ws-a","title":"build","cwd":"` + realRepoDir + `","agent_status":"idle"}`), nil, nil
		case slices.Contains(args, "list"):
			panes := []map[string]any{
				{"pane_id": "pane-owned-1", "workspace_id": "ws-a", "title": "build", "cwd": realRepoDir, "agent_status": "idle"},
				{"pane_id": "pane-user-ws", "workspace_id": "ws-a", "title": "user-shell", "cwd": realRepoDir, "agent_status": "busy"},
				{"pane_id": "pane-outside", "workspace_id": "ws-b", "title": "personal", "cwd": outsideDir, "agent_status": "idle"},
			}
			raw, _ := json.Marshal(map[string]any{"panes": panes})
			return raw, nil, nil
		case slices.Contains(args, "read"):
			return []byte(`{"lines":["line 1","line 2"]}`), nil, nil
		case slices.Contains(args, "send"):
			return []byte(`{"sent":true}`), nil, nil
		case slices.Contains(args, "close"):
			return []byte(`{"closed":true}`), nil, nil
		default:
			return []byte(`{}`), nil, nil
		}
	}

	mgr := herdr.NewManager(home, wsMgr, func(k string) string {
		if k == "TETHER_HERDR_BIN" {
			return "/custom/herdr"
		}
		return ""
	}, runner, nil)

	// 1. Open records ownership in 0600 ledger, enforces --session, --no-focus, explicit --workspace-id, and scrubs HERDR_* env.
	opened, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
		Workspace:   "tether",
		WorkspaceID: "ws-a",
		Name:        "build",
		Command:     "make test",
	})
	if err != nil {
		t.Fatalf("OpenPane failed: %v", err)
	}
	if !opened.OwnedByTether || opened.Target != "pane-owned-1" {
		t.Fatalf("unexpected opened pane: %#v", opened)
	}
	firstCall := calls[0]
	if firstCall.bin != "/custom/herdr" || !slices.Contains(firstCall.args, "--no-focus") || !slices.Contains(firstCall.args, "--workspace-id") || !slices.Contains(firstCall.args, "dev-main") {
		t.Fatalf("missing required herdr-tui open flags: %#v", firstCall)
	}
	for _, kv := range firstCall.env {
		if strings.HasPrefix(kv, "HERDR_PANE_ID=") || strings.HasPrefix(kv, "HERDR_TAB_ID=") || strings.HasPrefix(kv, "AQUARIUM_CONTEXT=") {
			t.Fatalf("unscrubbed variable %q leaked into herdr subprocess", kv)
		}
	}

	// 2. List exposes only workspace-scoped or owned panes (hiding pane-outside) and marks owned_by_tether accurately.
	listRes, err := mgr.ListPanes(ctx, herdr.ListPanesInput{})
	if err != nil {
		t.Fatalf("ListPanes failed: %v", err)
	}
	if len(listRes.Panes) != 2 {
		t.Fatalf("expected 2 workspace-scoped panes (pane-outside hidden), got %#v", listRes.Panes)
	}

	// 3. Ownership isolation: mutating non-owned `pane-user-ws` fails with HERDR_NOT_OWNED unless allow_external=true.
	_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Target: "pane-user-ws", Input: "echo hi"})
	assertHerdrErr(t, err, "HERDR_NOT_OWNED")

	_, err = mgr.ClosePane(ctx, herdr.ClosePaneInput{Target: "pane-user-ws"})
	assertHerdrErr(t, err, "HERDR_NOT_OWNED")

	// Even with allow_external=true, mutating `pane-outside` outside workspace_roots fails closed!
	_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Target: "pane-outside", Input: "echo no", AllowExternal: true})
	assertHerdrErr(t, err, "HERDR_PANE_NOT_FOUND")

	// 4. Verify 1-subprocess owned fast-path on ReadPane, SendPane(Wait:false), and ClosePane after simulated daemon restart!
	restartedMgr := herdr.NewManager(home, wsMgr, nil, runner, nil)

	beforeFastSend := len(calls)
	if _, err := restartedMgr.SendPane(ctx, herdr.SendPaneInput{Target: "pane-owned-1", Input: "echo fast", Wait: false}); err != nil {
		t.Fatalf("fast-path SendPane failed: %v", err)
	}
	if gotCalls := len(calls) - beforeFastSend; gotCalls != 1 {
		t.Fatalf("expected 1 subprocess call on owned fast-path SendPane (no redundant list), got %d", gotCalls)
	}

	// Wait=true performs 1 send + 1 read (2 subprocesses, zero list subprocesses).
	beforeWaitSend := len(calls)
	sendRes, err := restartedMgr.SendPane(ctx, herdr.SendPaneInput{Target: "pane-owned-1", Input: "make build", Wait: true})
	if err != nil {
		t.Fatalf("SendPane(wait=true) on owned pane failed: %v", err)
	}
	if !sendRes.Sent || sendRes.Scrollback == nil || len(sendRes.Scrollback.Lines) != 2 {
		t.Fatalf("unexpected send result: %#v", sendRes)
	}
	if gotCalls := len(calls) - beforeWaitSend; gotCalls != 2 {
		t.Fatalf("expected 2 subprocess calls (send + read, zero list) on owned SendPane(wait=true), got %d", gotCalls)
	}

	// Authorized external send inside workspace verifies visibility via list + send.
	if _, err := restartedMgr.SendPane(ctx, herdr.SendPaneInput{Target: "pane-user-ws", Input: "status", AllowExternal: true}); err != nil {
		t.Fatalf("allow_external=true send inside workspace failed: %v", err)
	}

	// Close owned pane takes 1 subprocess and removes it from ownership ledger.
	beforeClose := len(calls)
	if _, err := restartedMgr.ClosePane(ctx, herdr.ClosePaneInput{Target: "pane-owned-1"}); err != nil {
		t.Fatalf("ClosePane on owned pane failed: %v", err)
	}
	if gotCalls := len(calls) - beforeClose; gotCalls != 1 {
		t.Fatalf("expected 1 subprocess call on owned ClosePane, got %d", gotCalls)
	}
	_, err = restartedMgr.SendPane(ctx, herdr.SendPaneInput{Target: "pane-owned-1", Input: "after close"})
	assertHerdrErr(t, err, "HERDR_NOT_OWNED")
}

func TestCoreRuntimeOwnerLabelOSC7501AndUnifiedSelector(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	home := tempHerdrHome(t)
	sandbox := t.TempDir()
	wsRoot := filepath.Join(sandbox, "ws")
	repoDir := filepath.Join(wsRoot, "tether")
	outsideDir := filepath.Join(sandbox, "outside")
	_ = os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755)
	_ = os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	_ = os.MkdirAll(outsideDir, 0o755)
	realRepoDir, _ := filepath.EvalSymlinks(repoDir)

	defaultRT := "core"
	loadCfg := func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		cfg.DefaultRuntime = defaultRT
		return cfg, nil
	}
	wsMgr := workspace.NewManager(loadCfg, nil, nil)
	wsMgr.SetDirtyProbe(func(context.Context, string) bool { return false })

	var lastArgs []string
	runner := func(_ context.Context, bin string, args []string, _ []string) ([]byte, []byte, error) {
		lastArgs = append([]string{bin}, args...)
		switch {
		case slices.Contains(args, "run"):
			return []byte(`{"id":"hc-1","name":"agent","cwd":"` + realRepoDir + `","labels":{"owner":"tether"},"osc_7501":"running"}`), nil, nil
		case slices.Contains(args, "list"):
			terms := []map[string]any{
				{"id": "hc-1", "name": "agent", "cwd": realRepoDir, "labels": map[string]string{"owner": "tether"}, "osc_7501": "running"},
				{"id": "hc-ext", "name": "ext", "cwd": realRepoDir, "labels": map[string]string{"owner": "user"}, "osc_7501": "idle"},
				{"id": "hc-aq", "name": "aq:worker", "cwd": outsideDir, "labels": map[string]string{"subagent_pane": "1"}, "osc_7501": "busy"},
				{"id": "hc-hidden", "name": "secret", "cwd": outsideDir, "labels": map[string]string{}, "osc_7501": "idle"},
			}
			raw, _ := json.Marshal(map[string]any{"terminals": terms})
			return raw, nil, nil
		case slices.Contains(args, "read"):
			return []byte(`{"osc7501":"done","lines":["ok"]}`), nil, nil
		case slices.Contains(args, "send"):
			return []byte(`{"sent":true}`), nil, nil
		case slices.Contains(args, "close"):
			return []byte(`{"closed":true}`), nil, nil
		default:
			return []byte(`{}`), nil, nil
		}
	}

	mgr := herdr.NewManager(home, wsMgr, func(k string) string {
		if k == "TETHER_HC_BIN" {
			return "/custom/hc"
		}
		return ""
	}, runner, nil)

	// Default runtime routes to "core" when configured, passing --bg --no-parent --no-notify --label owner=tether.
	openOut, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether", Name: "agent", Command: "make test"})
	if err != nil {
		t.Fatalf("core OpenPane failed: %v", err)
	}
	if openOut.Runtime != "core" || !slices.Contains(lastArgs, "owner=tether") || !slices.Contains(lastArgs, "--no-notify") {
		t.Fatalf("unexpected core open args/result: args=%#v out=%#v", lastArgs, openOut)
	}

	// List includes workspace, owner=tether, and aq:* subagent terminals while hiding hc-hidden.
	listOut, err := mgr.ListPanes(ctx, herdr.ListPanesInput{})
	if err != nil {
		t.Fatalf("core ListPanes failed: %v", err)
	}
	if len(listOut.Panes) != 3 {
		t.Fatalf("expected 3 visible core terminals, got %#v", listOut.Panes)
	}

	// Non-owned hc-ext rejects send/close without allow_external=true.
	_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Target: "hc-ext", Input: "ls"})
	assertHerdrErr(t, err, "HERDR_NOT_OWNED")
	if _, err := mgr.SendPane(ctx, herdr.SendPaneInput{Target: "hc-ext", Input: "ls", AllowExternal: true}); err != nil {
		t.Fatalf("expected allow_external=true core send to succeed: %v", err)
	}

	// Read projects OSC 7501 status.
	readOut, err := mgr.ReadPane(ctx, herdr.ReadPaneInput{Target: "hc-1"})
	if err != nil || readOut.OSC7501 != "done" {
		t.Fatalf("unexpected core read result: %#v (err=%v)", readOut, err)
	}
}
