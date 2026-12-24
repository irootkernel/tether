package herdr_test

import (
	"context"
	"encoding/json"
	"errors"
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

func assertHerdrErr(t *testing.T, err error, code string) *domain.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected domain.Error %q, got nil", code)
	}
	de, ok := domain.AsError(err)
	if !ok || de.Code != code {
		t.Fatalf("expected domain.Error %q, got %v", code, err)
	}
	return de
}

func setupTestWorkspace(t *testing.T) (string, string, string, string) {
	t.Helper()
	sandbox := t.TempDir()
	wsRoot := filepath.Join(sandbox, "ws")
	repoA := filepath.Join(wsRoot, "tether")
	repoB := filepath.Join(wsRoot, "aquarium")
	outsideDir := filepath.Join(sandbox, "outside")
	for _, repo := range []string{repoA, repoB} {
		if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
			t.Fatalf("mkdir repo: %v", err)
		}
		_ = os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	}
	_ = os.MkdirAll(outsideDir, 0o755)
	realA, _ := filepath.EvalSymlinks(repoA)
	realB, _ := filepath.EvalSymlinks(repoB)
	realRoot, _ := filepath.EvalSymlinks(wsRoot)
	return realRoot, realA, realB, outsideDir
}

func TestLedgerCompositeSessionIsolationAndLegacyV010Compatibility(t *testing.T) {
	t.Parallel()
	home := tempHerdrHome(t)
	if err := config.EnsureHomeDirs(home, "state"); err != nil {
		t.Fatalf("EnsureHomeDirs: %v", err)
	}

	// Write a legacy v0.1.0 herdr-owned.json with bare pane_id key (no session prefix).
	legacyJSON := `{
  "panes": {
    "w1:p1": {
      "pane_id": "w1:p1",
      "workspace": "/tmp/ws/tether",
      "created_at": "2026-12-24T00:00:00Z"
    }
  }
}
`
	if err := config.WriteFileAtomic0600(config.HerdrLedgerPath(home), []byte(legacyJSON)); err != nil {
		t.Fatalf("write legacy ledger: %v", err)
	}

	ledger := herdr.NewLedger(home, nil)
	if ok, err := ledger.IsOwned("", "w1:p1"); err != nil || !ok {
		t.Fatalf("expected legacy bare w1:p1 to match default empty session (ok=%v err=%v)", ok, err)
	}
	if ok, err := ledger.IsOwned("default", "w1:p1"); err != nil || !ok {
		t.Fatalf("expected legacy bare w1:p1 to match \"default\" session (ok=%v err=%v)", ok, err)
	}
	if ok, err := ledger.IsOwned("rk-aquarium", "w1:p1"); err != nil || ok {
		t.Fatalf("legacy default w1:p1 must NOT leak ownership to rk-aquarium (ok=%v err=%v)", ok, err)
	}

	// Record identical pane_id w1:p1 in rk-aquarium; rk-product must remain unowned!
	if err := ledger.Record("rk-aquarium", "w1:p1", "/tmp/ws/aquarium"); err != nil {
		t.Fatalf("Record rk-aquarium/w1:p1: %v", err)
	}
	if ok, _ := ledger.IsOwned("rk-aquarium", "w1:p1"); !ok {
		t.Fatalf("expected rk-aquarium/w1:p1 to be owned")
	}
	if ok, _ := ledger.IsOwned("rk-product", "w1:p1"); ok {
		t.Fatalf("rk-aquarium/w1:p1 must NOT grant ownership to rk-product/w1:p1")
	}

	// Removing rk-aquarium/w1:p1 preserves default/w1:p1.
	if err := ledger.Remove("rk-aquarium", "w1:p1"); err != nil {
		t.Fatalf("Remove rk-aquarium/w1:p1: %v", err)
	}
	if ok, _ := ledger.IsOwned("rk-aquarium", "w1:p1"); ok {
		t.Fatalf("expected rk-aquarium/w1:p1 removed")
	}
	if ok, _ := ledger.IsOwned("default", "w1:p1"); !ok {
		t.Fatalf("expected default/w1:p1 preserved")
	}
}

func TestTUIRuntime095MultiSessionWorkspacePlacementMultilineAndFastPath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	home := tempHerdrHome(t)
	wsRoot, realTetherDir, realAquariumDir, outsideDir := setupTestWorkspace(t)

	loadCfg := func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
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

	// Simulate two live named herdr 0.9.5 sessions: rk-aquarium and rk-product, BOTH having w1:p1!
	aquariumPanes := []map[string]any{
		{"pane_id": "w1:p1", "workspace_id": "w1", "tab_id": "w1:t1", "label": "aq-main", "cwd": realAquariumDir, "agent_status": "idle"},
		{"pane_id": "w2:p1", "workspace_id": "w2", "tab_id": "w2:t1", "label": "personal", "cwd": outsideDir, "agent_status": "idle"},
	}
	productPanes := []map[string]any{
		{"pane_id": "w1:p1", "workspace_id": "w1", "tab_id": "w1:t1", "label": "prod-user-shell", "cwd": realTetherDir, "agent_status": "working"},
	}

	runner := func(_ context.Context, bin string, args []string, env []string) ([]byte, []byte, error) {
		calls = append(calls, recordedCall{bin: bin, args: append([]string{}, args...), env: append([]string{}, env...)})
		if bin == "/custom/hc" {
			return nil, []byte("hc server not running"), errors.New("exit 1")
		}

		var sess string
		rest := args
		if len(rest) >= 2 && rest[0] == "--session" {
			sess = rest[1]
			rest = rest[2:]
		}
		// Ensure no unexpected --json on socket commands other than `session list --json`.
		if !(len(rest) >= 2 && rest[0] == "session" && rest[1] == "list") && slices.Contains(rest, "--json") {
			return nil, []byte("unexpected argument '--json'"), errors.New("exit 2")
		}

		switch {
		case len(rest) >= 2 && rest[0] == "session" && rest[1] == "list":
			return []byte(`{"sessions":[
				{"name":"default","default":true,"running":false},
				{"name":"rk-aquarium","default":false,"running":true},
				{"name":"rk-product","default":false,"running":true}
			]}`), nil, nil

		case len(rest) >= 2 && rest[0] == "pane" && rest[1] == "list":
			var panes []map[string]any
			switch sess {
			case "rk-aquarium":
				panes = aquariumPanes
			case "rk-product":
				panes = productPanes
			}
			raw, _ := json.Marshal(map[string]any{"id": "1", "result": map[string]any{"type": "pane_list", "panes": panes}})
			return raw, nil, nil

		case len(rest) >= 2 && rest[0] == "workspace" && rest[1] == "list":
			return []byte(`{"id":"1","result":{"type":"workspace_list","workspaces":[{"workspace_id":"w1","label":"main"}]}}`), nil, nil

		case len(rest) >= 2 && rest[0] == "workspace" && rest[1] == "create":
			if !slices.Contains(rest, "--no-focus") {
				return nil, []byte("missing --no-focus"), errors.New("exit 2")
			}
			aquariumPanes = append(aquariumPanes, map[string]any{
				"pane_id": "w3:p1", "workspace_id": "w3", "tab_id": "w3:t1", "label": "tether-dev", "cwd": realTetherDir, "agent_status": "idle",
			})
			return []byte(`{"id":"2","result":{"type":"workspace_created","workspace":{"workspace_id":"w3","label":"tether-dev"},"tab":{"tab_id":"w3:t1","workspace_id":"w3","label":"tether-dev"},"root_pane":{"pane_id":"w3:p1","tab_id":"w3:t1","workspace_id":"w3","cwd":"` + realTetherDir + `","agent_status":"idle"}}}`), nil, nil

		case len(rest) >= 2 && rest[0] == "tab" && rest[1] == "create":
			if !slices.Contains(rest, "--no-focus") || !slices.Contains(rest, "--workspace") {
				return nil, []byte("missing --no-focus or --workspace"), errors.New("exit 2")
			}
			return []byte(`{"id":"3","result":{"type":"tab_created","tab":{"tab_id":"w1:t2","workspace_id":"w1","label":"aq-job"},"root_pane":{"pane_id":"w1:p2","tab_id":"w1:t2","workspace_id":"w1","cwd":"` + realAquariumDir + `","agent_status":"idle"}}}`), nil, nil

		case len(rest) >= 2 && rest[0] == "pane" && rest[1] == "run":
			return []byte(`{"id":"4","result":{"type":"ok"}}`), nil, nil

		case len(rest) >= 2 && rest[0] == "pane" && rest[1] == "send-text":
			return []byte(`{"id":"5","result":{"type":"ok"}}`), nil, nil

		case len(rest) >= 2 && rest[0] == "pane" && rest[1] == "send-keys":
			return []byte(`{"id":"6","result":{"type":"ok"}}`), nil, nil

		case len(rest) >= 2 && rest[0] == "pane" && rest[1] == "read":
			return []byte(`{"id":"7","result":{"type":"pane_read","read":{"pane_id":"w3:p1","workspace_id":"w3","tab_id":"w3:t1","source":"recent-unwrapped","format":"text","text":"line 1\nline 2\n","revision":1,"truncated":false}}}`), nil, nil

		case len(rest) >= 2 && rest[0] == "pane" && rest[1] == "close":
			return []byte(`{"id":"8","result":{"type":"ok"}}`), nil, nil

		default:
			return nil, []byte("unknown command: " + strings.Join(rest, " ")), errors.New("exit 2")
		}
	}

	getenv := func(k string) string {
		switch k {
		case "TETHER_HERDR_BIN":
			return "/custom/herdr"
		case "TETHER_HC_BIN":
			return "/custom/hc"
		default:
			return ""
		}
	}
	mgr := herdr.NewManager(home, wsMgr, getenv, runner, nil)

	// 1. Flag injection guards on session, workspace_id, and target fail closed with 0 subprocesses!
	beforeReject := len(calls)
	_, err := mgr.ListPanes(ctx, herdr.ListPanesInput{Session: "--evil"})
	assertHerdrErr(t, err, "INVALID_ARGUMENTS")
	_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{Runtime: "tui", Session: "rk-aquarium", Workspace: "tether", WorkspaceID: "ws-invalid"})
	assertHerdrErr(t, err, "INVALID_ARGUMENTS")
	_, err = mgr.ReadPane(ctx, herdr.ReadPaneInput{Runtime: "tui", Session: "rk-aquarium", Target: "--help"})
	assertHerdrErr(t, err, "INVALID_ARGUMENTS")
	if len(calls) != beforeReject {
		t.Fatalf("expected 0 subprocesses on invalid arguments, got %d", len(calls)-beforeReject)
	}

	// 2. Ambiguous target session (2 active TUI sessions rk-aquarium & rk-product) fails closed with HERDR_SESSION_REQUIRED!
	ambigErr := assertHerdrErr(t, func() error {
		_, e := mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether"})
		return e
	}(), "HERDR_SESSION_REQUIRED")
	if ambigErr.Details == nil {
		t.Fatalf("expected candidates details on HERDR_SESSION_REQUIRED: %#v", ambigErr)
	}
	_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "tui", Target: "w1:p1", Input: "pwd"})
	assertHerdrErr(t, err, "HERDR_SESSION_REQUIRED")

	// 3. Opening `tether` in `rk-aquarium` (where only `aquarium` w1 exists) invokes `workspace create --no-focus`, NOT polluting w1!
	openedWS, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
		Runtime:   "tui",
		Session:   "rk-aquarium",
		Workspace: "tether",
		Name:      "tether-dev",
		Command:   "make test",
	})
	if err != nil {
		t.Fatalf("OpenPane workspace create failed: %v", err)
	}
	if openedWS.Target != "w3:p1" || openedWS.WorkspaceID != "w3" || openedWS.TabID != "w3:t1" || openedWS.Session != "rk-aquarium" || !openedWS.OwnedByTether {
		t.Fatalf("unexpected workspace-created pane: %#v", openedWS)
	}

	// 4. Opening `aquarium` in `rk-aquarium` (where w1 already has cwd == realAquariumDir) invokes `tab create --workspace w1 --no-focus`!
	callsBeforeTab := len(calls)
	openedTab, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
		Runtime:   "tui",
		Session:   "rk-aquarium",
		Workspace: "aquarium",
		Name:      "aq-job",
	})
	if err != nil {
		t.Fatalf("OpenPane tab create failed: %v", err)
	}
	if openedTab.Target != "w1:p2" || openedTab.WorkspaceID != "w1" {
		t.Fatalf("expected tab created inside matched w1, got %#v", openedTab)
	}
	sawTabCreate := false
	for _, c := range calls[callsBeforeTab:] {
		if slices.Contains(c.args, "tab") && slices.Contains(c.args, "create") && slices.Contains(c.args, "w1") && slices.Contains(c.args, "--no-focus") {
			sawTabCreate = true
		}
		for _, kv := range c.env {
			if strings.HasPrefix(kv, "HERDR_PANE_ID=") || strings.HasPrefix(kv, "HERDR_TAB_ID=") || strings.HasPrefix(kv, "AQUARIUM_CONTEXT=") {
				t.Fatalf("unscrubbed variable %q leaked into herdr subprocess", kv)
			}
		}
	}
	if !sawTabCreate {
		t.Fatalf("expected `herdr --session rk-aquarium tab create --workspace w1 ... --no-focus`")
	}

	// 5. Unified ListPanes (`runtime` omitted -> "all") discovers both TUI sessions while gracefully reporting offline `core`!
	listRes, err := mgr.ListPanes(ctx, herdr.ListPanesInput{})
	if err != nil {
		t.Fatalf("unified ListPanes failed: %v", err)
	}
	if listRes.Runtime != "all" || len(listRes.Panes) != 3 {
		t.Fatalf("expected 3 workspace-scoped panes across rk-aquarium & rk-product (outsideDir hidden), got %#v", listRes)
	}

	// 6. Cross-session `w1:p1` ownership isolation: recording `rk-aquarium/w1:p1` as owned must NOT allow mutating `rk-product/w1:p1`!
	_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{
		Runtime:     "tui",
		Session:     "rk-aquarium",
		Workspace:   "aquarium",
		WorkspaceID: "w1",
		Name:        "extra",
	})
	if err != nil {
		t.Fatalf("explicit WorkspaceID OpenPane failed: %v", err)
	}
	_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "tui", Session: "rk-product", Target: "w1:p1", Input: "whoami"})
	assertHerdrErr(t, err, "HERDR_NOT_OWNED")

	// 7. 1-subprocess owned fast-path for single-line SendPane(Wait:false) across simulated restart, and bracketed-paste multiline SendPane!
	restartedMgr := herdr.NewManager(home, wsMgr, getenv, runner, nil)

	beforeFast := len(calls)
	if _, err := restartedMgr.SendPane(ctx, herdr.SendPaneInput{
		Runtime: "tui",
		Session: "rk-aquarium",
		Target:  "w3:p1",
		Input:   "go test ./...",
		Wait:    false,
	}); err != nil {
		t.Fatalf("1-subprocess fast-path SendPane failed: %v", err)
	}
	if got := len(calls) - beforeFast; got != 1 {
		t.Fatalf("expected 1 subprocess (`pane run`) on owned fast-path SendPane, got %d", got)
	}
	if !slices.Contains(calls[len(calls)-1].args, "run") {
		t.Fatalf("expected `pane run`, got %#v", calls[len(calls)-1].args)
	}

	// Multiline prompt uses bracketed-paste `pane send-text` + `pane send-keys enter` + `pane read` (Wait: true).
	multiRes, err := restartedMgr.SendPane(ctx, herdr.SendPaneInput{
		Runtime: "tui",
		Session: "rk-aquarium",
		Target:  "w3:p1",
		Input:   "step 1\nstep 2",
		Wait:    true,
	})
	if err != nil {
		t.Fatalf("multiline SendPane failed: %v", err)
	}
	if multiRes.Scrollback == nil || len(multiRes.Scrollback.Lines) != 2 {
		t.Fatalf("expected 2 unwrapped scrollback lines, got %#v", multiRes)
	}
	sendTextArgs := calls[len(calls)-3].args
	sendKeysArgs := calls[len(calls)-2].args
	if !slices.Contains(sendTextArgs, "send-text") || !strings.Contains(sendTextArgs[len(sendTextArgs)-1], "\x1b[200~step 1\nstep 2\x1b[201~") {
		t.Fatalf("expected bracketed-paste send-text, got %#v", sendTextArgs)
	}
	if !slices.Contains(sendKeysArgs, "send-keys") || sendKeysArgs[len(sendKeysArgs)-1] != "enter" {
		t.Fatalf("expected send-keys enter, got %#v", sendKeysArgs)
	}

	// 8. 1-subprocess owned ClosePane removes `(rk-aquarium, w3:p1)` from ledger.
	beforeClose := len(calls)
	if _, err := restartedMgr.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "tui", Session: "rk-aquarium", Target: "w3:p1"}); err != nil {
		t.Fatalf("ClosePane failed: %v", err)
	}
	if got := len(calls) - beforeClose; got != 1 {
		t.Fatalf("expected 1 subprocess (`pane close`) on owned ClosePane, got %d", got)
	}
	_, err = restartedMgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "tui", Session: "rk-aquarium", Target: "w3:p1", Input: "echo after"})
	assertHerdrErr(t, err, "HERDR_NOT_OWNED")
}

func TestCoreRuntime0120PositionalCLIHCSessionBlockedGuardAndCrossRuntimeAmbiguity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	home := tempHerdrHome(t)
	wsRoot, realRepoDir, _, outsideDir := setupTestWorkspace(t)

	loadCfg := func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		return cfg, nil
	}
	wsMgr := workspace.NewManager(loadCfg, nil, nil)
	wsMgr.SetDirtyProbe(func(context.Context, string) bool { return false })

	type hcCall struct {
		bin  string
		args []string
		env  []string
	}
	var calls []hcCall
	blockedState := false

	runner := func(_ context.Context, bin string, args []string, env []string) ([]byte, []byte, error) {
		calls = append(calls, hcCall{bin: bin, args: append([]string{}, args...), env: append([]string{}, env...)})
		if bin == "/custom/herdr" {
			// Simulate 1 running herdr-tui session alongside live herdr-core (Herdr Desktop)!
			if len(args) >= 2 && args[0] == "session" && args[1] == "list" {
				return []byte(`{"sessions":[{"name":"rk-aquarium","default":false,"running":true}]}`), nil, nil
			}
			return []byte(`{"id":"1","result":{"type":"pane_list","panes":[{"pane_id":"w1:p1","workspace_id":"w1","tab_id":"w1:t1","label":"tui-pane","cwd":"` + realRepoDir + `","agent_status":"idle"}]}}`), nil, nil
		}

		// Ensure deprecated v0.1.0 verbs/flags are never emitted!
		for _, bad := range []string{"list", "close", "--target", "--input", "--command", "--force"} {
			if slices.Contains(args, bad) {
				return nil, []byte("deprecated flag/verb: " + bad), errors.New("exit 2")
			}
		}

		switch args[0] {
		case "ls":
			terms := []map[string]any{
				{"address": "t3", "name": "core-agent", "state": "live", "cwd": realRepoDir, "labels": map[string]string{"owner": "tether"}, "status": map[string]any{"state": "working"}},
				{"address": "t4", "name": "desktop-user", "state": "live", "cwd": realRepoDir, "labels": map[string]string{"owner": "user"}, "status": map[string]any{"state": "idle"}},
				{"address": "t5", "name": "aq:helper", "state": "live", "cwd": outsideDir, "labels": map[string]string{"subagent_pane": "1"}, "status": map[string]any{"state": "done"}},
				{"address": "t6", "name": "done-old", "state": "finished", "cwd": realRepoDir, "labels": map[string]string{"owner": "tether"}},
				{"address": "t7", "name": "secret", "state": "live", "cwd": outsideDir, "labels": map[string]string{}},
			}
			raw, _ := json.Marshal(terms)
			return raw, nil, nil

		case "run":
			return []byte(`{"address":"t8","name":"core-job","state":"live","cwd":"` + realRepoDir + `","labels":{"owner":"tether"},"status":{"state":"idle"}}`), nil, nil

		case "get":
			target := args[len(args)-1]
			switch target {
			case "t3", "t8":
				st := map[string]any{"state": "idle"}
				if blockedState {
					st = map[string]any{"state": "blocked", "kind": "permission"}
				}
				raw, _ := json.Marshal(map[string]any{
					"address": target, "name": "core-agent", "state": "live", "cwd": realRepoDir,
					"labels": map[string]string{"owner": "tether"}, "status": st,
				})
				return raw, nil, nil
			case "t4":
				raw, _ := json.Marshal(map[string]any{
					"address": "t4", "name": "desktop-user", "state": "live", "cwd": realRepoDir,
					"labels": map[string]string{"owner": "user"}, "status": map[string]any{"state": "idle"},
				})
				return raw, nil, nil
			default:
				return nil, []byte("not found"), errors.New("exit 1")
			}

		case "read":
			return []byte(`{"address":"t3","status":{"state":"done"},"text":"Selected: gemini\nready\n"}`), nil, nil

		case "send", "kill", "rm":
			return []byte(`{"ok":true}`), nil, nil

		default:
			return nil, []byte("unknown hc verb " + args[0]), errors.New("exit 2")
		}
	}

	mgr := herdr.NewManager(home, wsMgr, func(k string) string {
		switch k {
		case "TETHER_HERDR_BIN":
			return "/custom/herdr"
		case "TETHER_HC_BIN":
			return "/custom/hc"
		default:
			return ""
		}
	}, runner, nil)

	// 1. Cross-runtime ambiguity: both `tui:rk-aquarium` and `core:default` are live, so omitted runtime+session on OpenPane fails closed!
	crossAmbig := assertHerdrErr(t, func() error {
		_, e := mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether"})
		return e
	}(), "HERDR_SESSION_REQUIRED")
	cands, _ := crossAmbig.Details["candidates"].([]string)
	if !slices.Contains(cands, "tui:rk-aquarium") || !slices.Contains(cands, "core:default") {
		t.Fatalf("expected both tui:rk-aquarium and core:default in candidates, got %#v", crossAmbig.Details)
	}

	// 2. Unified ListPanes (`runtime` omitted -> "all") returns panes from BOTH `tui:rk-aquarium` and `core:default` (skipping finished t6 and outside t7)!
	allList, err := mgr.ListPanes(ctx, herdr.ListPanesInput{})
	if err != nil {
		t.Fatalf("unified ListPanes failed: %v", err)
	}
	if len(allList.Sessions) != 2 || len(allList.Panes) != 4 {
		t.Fatalf("expected 2 sessions and 4 panes (1 tui + 3 live scoped core), got sessions=%#v panes=%#v", allList.Sessions, allList.Panes)
	}

	// 3. Invalid core `--name` slug rejected before spawning hc; valid `core-job` passes `-- /bin/zsh -lc <cmd>` and forwards HC_SESSION.
	_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{Runtime: "core", Workspace: "tether", Name: "Bad Name!"})
	assertHerdrErr(t, err, "INVALID_ARGUMENTS")

	opened, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
		Runtime:   "core",
		Session:   "desktop-alt",
		Workspace: "tether",
		Name:      "core-job",
		Command:   "make build",
	})
	if err != nil {
		t.Fatalf("core OpenPane failed: %v", err)
	}
	if opened.Target != "t8" || opened.Session != "desktop-alt" || !opened.OwnedByTether {
		t.Fatalf("unexpected opened core terminal: %#v", opened)
	}
	openCall := calls[len(calls)-1]
	if !slices.Contains(openCall.args, "--") || !slices.Contains(openCall.args, "/bin/zsh") || !slices.Contains(openCall.env, "HC_SESSION=desktop-alt") {
		t.Fatalf("expected `-- /bin/zsh -lc make build` and HC_SESSION=desktop-alt, got args=%#v env=%#v", openCall.args, openCall.env)
	}

	// 4. Non-owned `t4` requires allow_external=true; owned `t3` safely passes `--` before leading-dash inputs!
	_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: "t4", Input: "ls"})
	assertHerdrErr(t, err, "HERDR_NOT_OWNED")

	if _, err := mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: "t3", Input: "--help", Wait: true}); err != nil {
		t.Fatalf("core SendPane with leading-dash input failed: %v", err)
	}

	// 5. Blocked terminal refuses `hc send` with HERDR_PANE_BLOCKED (never passing `--force`)!
	blockedState = true
	_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: "t3", Input: "y"})
	assertHerdrErr(t, err, "HERDR_PANE_BLOCKED")
	blockedState = false

	// 6. Close invokes `hc kill --json t3` followed by best-effort `hc rm --json t3`.
	beforeClose := len(calls)
	if _, err := mgr.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "core", Target: "t3"}); err != nil {
		t.Fatalf("core ClosePane failed: %v", err)
	}
	closeCalls := calls[beforeClose:]
	if len(closeCalls) != 3 || closeCalls[0].args[0] != "get" || closeCalls[1].args[0] != "kill" || closeCalls[2].args[0] != "rm" {
		t.Fatalf("expected get -> kill -> rm sequence on core ClosePane, got %#v", closeCalls)
	}
}
