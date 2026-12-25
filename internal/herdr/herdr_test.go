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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/herdr"
	"tether/internal/workspace"
)

func TestHerdr(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal Herdr Runtime Suite")
}

func tempHerdrHome() string {
	base, err := os.MkdirTemp("/tmp", "tt-hd-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

func assertHerdrErr(err error, code string) *domain.Error {
	GinkgoHelper()
	Expect(err).To(HaveOccurred())
	de, ok := domain.AsError(err)
	Expect(ok).To(BeTrue(), "expected *domain.Error %q, got %v", code, err)
	Expect(de.Code).To(Equal(code))
	return de
}

func setupTestWorkspace() (string, string, string, string) {
	GinkgoHelper()
	sandbox := GinkgoT().TempDir()
	wsRoot := filepath.Join(sandbox, "ws")
	repoA := filepath.Join(wsRoot, "tether")
	repoB := filepath.Join(wsRoot, "aquarium")
	outsideDir := filepath.Join(sandbox, "outside")
	for _, repo := range []string{repoA, repoB} {
		Expect(os.MkdirAll(filepath.Join(repo, ".git"), 0o755)).To(Succeed())
		_ = os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	}
	_ = os.MkdirAll(outsideDir, 0o755)
	realA, _ := filepath.EvalSymlinks(repoA)
	realB, _ := filepath.EvalSymlinks(repoB)
	realRoot, _ := filepath.EvalSymlinks(wsRoot)
	return realRoot, realA, realB, outsideDir
}

var _ = Describe("Multi-session herdr-tui (0.9.5+) and Herdr Desktop herdr-core (hc 0.1.20+) adapters", func() {
	It("isolates ledger ownership by composite (session, pane_id) while reading legacy bare entries", func() {
		home := tempHerdrHome()
		Expect(config.EnsureHomeDirs(home, "state")).To(Succeed())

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
		Expect(config.WriteFileAtomic0600(config.HerdrLedgerPath(home), []byte(legacyJSON))).To(Succeed())

		ledger := herdr.NewLedger(home, nil)
		ok, err := ledger.IsOwned("", "w1:p1")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())

		ok, err = ledger.IsOwned("default", "w1:p1")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())

		ok, err = ledger.IsOwned("work-alpha", "w1:p1")
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeFalse())

		Expect(ledger.Record("work-alpha", "w1:p1", "/tmp/ws/aquarium")).To(Succeed())
		ok, _ = ledger.IsOwned("work-alpha", "w1:p1")
		Expect(ok).To(BeTrue())
		ok, _ = ledger.IsOwned("work-beta", "w1:p1")
		Expect(ok).To(BeFalse())

		Expect(ledger.Remove("work-alpha", "w1:p1")).To(Succeed())
		ok, _ = ledger.IsOwned("work-alpha", "w1:p1")
		Expect(ok).To(BeFalse())
		ok, _ = ledger.IsOwned("default", "w1:p1")
		Expect(ok).To(BeTrue())
	})

	It("enforces --no-focus workspace/tab placement, HERDR_SESSION_REQUIRED, multiline paste, and 1-subprocess fast paths on tui", func() {
		ctx := context.Background()

		home := tempHerdrHome()
		wsRoot, realTetherDir, realAquariumDir, outsideDir := setupTestWorkspace()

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

		alphaPanes := []map[string]any{
			{"pane_id": "w1:p1", "workspace_id": "w1", "tab_id": "w1:t1", "label": "aq-main", "cwd": realAquariumDir, "agent_status": "idle"},
			{"pane_id": "w2:p1", "workspace_id": "w2", "tab_id": "w2:t1", "label": "personal", "cwd": outsideDir, "agent_status": "idle"},
		}
		betaPanes := []map[string]any{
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
			if !(len(rest) >= 2 && rest[0] == "session" && rest[1] == "list") && slices.Contains(rest, "--json") {
				return nil, []byte("unexpected argument '--json'"), errors.New("exit 2")
			}

			switch {
			case len(rest) >= 2 && rest[0] == "session" && rest[1] == "list":
				return []byte(`{"sessions":[
					{"name":"default","default":true,"running":false},
					{"name":"work-alpha","default":false,"running":true},
					{"name":"work-beta","default":false,"running":true}
				]}`), nil, nil

			case len(rest) >= 2 && rest[0] == "pane" && rest[1] == "list":
				var panes []map[string]any
				switch sess {
				case "work-alpha":
					panes = alphaPanes
				case "work-beta":
					panes = betaPanes
				}
				raw, _ := json.Marshal(map[string]any{"id": "1", "result": map[string]any{"type": "pane_list", "panes": panes}})
				return raw, nil, nil

			case len(rest) >= 2 && rest[0] == "workspace" && rest[1] == "list":
				return []byte(`{"id":"1","result":{"type":"workspace_list","workspaces":[{"workspace_id":"w1","label":"main"}]}}`), nil, nil

			case len(rest) >= 2 && rest[0] == "workspace" && rest[1] == "create":
				if !slices.Contains(rest, "--no-focus") {
					return nil, []byte("missing --no-focus"), errors.New("exit 2")
				}
				alphaPanes = append(alphaPanes, map[string]any{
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

		beforeReject := len(calls)
		_, err := mgr.ListPanes(ctx, herdr.ListPanesInput{Session: "--evil"})
		assertHerdrErr(err, "INVALID_ARGUMENTS")
		_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{Runtime: "tui", Session: "work-alpha", Workspace: "tether", WorkspaceID: "ws-invalid"})
		assertHerdrErr(err, "INVALID_ARGUMENTS")
		_, err = mgr.ReadPane(ctx, herdr.ReadPaneInput{Runtime: "tui", Session: "work-alpha", Target: "--help"})
		assertHerdrErr(err, "INVALID_ARGUMENTS")
		Expect(len(calls)).To(Equal(beforeReject))

		_, openAmbigErr := mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether"})
		ambigErr := assertHerdrErr(openAmbigErr, "HERDR_SESSION_REQUIRED")
		Expect(ambigErr.Details).NotTo(BeNil())
		_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "tui", Target: "w1:p1", Input: "pwd"})
		assertHerdrErr(err, "HERDR_SESSION_REQUIRED")

		openedWS, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Runtime:   "tui",
			Session:   "work-alpha",
			Workspace: "tether",
			Name:      "tether-dev",
			Command:   "make test",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(openedWS.Target).To(Equal("w3:p1"))
		Expect(openedWS.WorkspaceID).To(Equal("w3"))
		Expect(openedWS.TabID).To(Equal("w3:t1"))
		Expect(openedWS.Session).To(Equal("work-alpha"))
		Expect(openedWS.OwnedByTether).To(BeTrue())

		callsBeforeTab := len(calls)
		openedTab, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Runtime:   "tui",
			Session:   "work-alpha",
			Workspace: "aquarium",
			Name:      "aq-job",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(openedTab.Target).To(Equal("w1:p2"))
		Expect(openedTab.WorkspaceID).To(Equal("w1"))

		sawTabCreate := false
		for _, c := range calls[callsBeforeTab:] {
			if slices.Contains(c.args, "tab") && slices.Contains(c.args, "create") && slices.Contains(c.args, "w1") && slices.Contains(c.args, "--no-focus") {
				sawTabCreate = true
			}
			for _, kv := range c.env {
				Expect(strings.HasPrefix(kv, "HERDR_PANE_ID=")).To(BeFalse())
				Expect(strings.HasPrefix(kv, "HERDR_TAB_ID=")).To(BeFalse())
				Expect(strings.HasPrefix(kv, "AQUARIUM_CONTEXT=")).To(BeFalse())
			}
		}
		Expect(sawTabCreate).To(BeTrue())

		listRes, err := mgr.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(listRes.Runtime).To(Equal("all"))
		Expect(listRes.Panes).To(HaveLen(3))

		_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Runtime:     "tui",
			Session:     "work-alpha",
			Workspace:   "aquarium",
			WorkspaceID: "w1",
			Name:        "extra",
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "tui", Session: "work-beta", Target: "w1:p1", Input: "whoami"})
		assertHerdrErr(err, "HERDR_NOT_OWNED")

		restartedMgr := herdr.NewManager(home, wsMgr, getenv, runner, nil)

		beforeFast := len(calls)
		_, err = restartedMgr.SendPane(ctx, herdr.SendPaneInput{
			Runtime: "tui",
			Session: "work-alpha",
			Target:  "w3:p1",
			Input:   "go test ./...",
			Wait:    false,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(len(calls) - beforeFast).To(Equal(1))
		Expect(calls[len(calls)-1].args).To(ContainElement("run"))

		multiRes, err := restartedMgr.SendPane(ctx, herdr.SendPaneInput{
			Runtime: "tui",
			Session: "work-alpha",
			Target:  "w3:p1",
			Input:   "step 1\nstep 2",
			Wait:    true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(multiRes.Scrollback).NotTo(BeNil())
		Expect(multiRes.Scrollback.Lines).To(HaveLen(2))
		sendTextArgs := calls[len(calls)-3].args
		sendKeysArgs := calls[len(calls)-2].args
		Expect(sendTextArgs).To(ContainElement("send-text"))
		Expect(sendTextArgs[len(sendTextArgs)-1]).To(ContainSubstring("\x1b[200~step 1\nstep 2\x1b[201~"))
		Expect(sendKeysArgs).To(ContainElement("send-keys"))
		Expect(sendKeysArgs[len(sendKeysArgs)-1]).To(Equal("enter"))

		beforeClose := len(calls)
		_, err = restartedMgr.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "tui", Session: "work-alpha", Target: "w3:p1"})
		Expect(err).NotTo(HaveOccurred())
		Expect(len(calls) - beforeClose).To(Equal(1))
		_, err = restartedMgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "tui", Session: "work-alpha", Target: "w3:p1", Input: "echo after"})
		assertHerdrErr(err, "HERDR_NOT_OWNED")
	})

	It("drives hc 0.1.20+ positional CLI, HC_SESSION routing, blocked-pane protection, and cross-runtime ambiguity checks", func() {
		ctx := context.Background()

		home := tempHerdrHome()
		wsRoot, realRepoDir, _, outsideDir := setupTestWorkspace()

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
				if len(args) >= 2 && args[0] == "session" && args[1] == "list" {
					return []byte(`{"sessions":[{"name":"work-alpha","default":false,"running":true}]}`), nil, nil
				}
				return []byte(`{"id":"1","result":{"type":"pane_list","panes":[{"pane_id":"w1:p1","workspace_id":"w1","tab_id":"w1:t1","label":"tui-pane","cwd":"` + realRepoDir + `","agent_status":"idle"}]}}`), nil, nil
			}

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

		_, crossOpenErr := mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether"})
		crossAmbig := assertHerdrErr(crossOpenErr, "HERDR_SESSION_REQUIRED")
		cands, _ := crossAmbig.Details["candidates"].([]string)
		Expect(cands).To(ContainElements("tui:work-alpha", "core:default"))

		allList, err := mgr.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(allList.Sessions).To(HaveLen(2))
		Expect(allList.Panes).To(HaveLen(4))

		_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{Runtime: "core", Workspace: "tether", Name: "Bad Name!"})
		assertHerdrErr(err, "INVALID_ARGUMENTS")

		opened, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Runtime:   "core",
			Session:   "desktop-alt",
			Workspace: "tether",
			Name:      "core-job",
			Command:   "make build",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(opened.Target).To(Equal("t8"))
		Expect(opened.Session).To(Equal("desktop-alt"))
		Expect(opened.OwnedByTether).To(BeTrue())
		openCall := calls[len(calls)-1]
		Expect(openCall.args).To(ContainElements("--", "/bin/zsh"))
		Expect(openCall.env).To(ContainElement("HC_SESSION=desktop-alt"))

		_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: "t4", Input: "ls"})
		assertHerdrErr(err, "HERDR_NOT_OWNED")

		_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: "t3", Input: "--help", Wait: true})
		Expect(err).NotTo(HaveOccurred())

		blockedState = true
		_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: "t3", Input: "y"})
		assertHerdrErr(err, "HERDR_PANE_BLOCKED")
		blockedState = false

		beforeClose := len(calls)
		_, err = mgr.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "core", Target: "t3"})
		Expect(err).NotTo(HaveOccurred())
		closeCalls := calls[beforeClose:]
		Expect(closeCalls).To(HaveLen(3))
		Expect(closeCalls[0].args[0]).To(Equal("get"))
		Expect(closeCalls[1].args[0]).To(Equal("kill"))
		Expect(closeCalls[2].args[0]).To(Equal("rm"))
	})
})
