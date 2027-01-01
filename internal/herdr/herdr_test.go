package herdr_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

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

func mustJSON(v any) []byte {
	GinkgoHelper()
	raw, err := json.Marshal(v)
	Expect(err).NotTo(HaveOccurred())
	return raw
}

func assertHerdrErr(err error, code string) *domain.Error {
	GinkgoHelper()
	Expect(err).To(HaveOccurred())
	de, ok := domain.AsError(err)
	Expect(ok).To(BeTrue(), "expected *domain.Error %q, got %v", code, err)
	Expect(de.Code).To(Equal(code))
	return de
}

func testDefaultConfig(wsRoot string) config.Config {
	cfg := config.Default()
	cfg.WorkspaceRoots = wsRoot
	return cfg
}

func readyCoreProbe(_ context.Context, _ string, _ func(string) string) herdr.CoreProbeResult {
	return herdr.CoreProbeResult{
		Reachable:  true,
		CoreID:     "core-test",
		PID:        999,
		Version:    "0.1.23",
		SocketPath: "/tmp/mock.sock",
	}
}

func noopAirlock(_ context.Context, _, _ string, _ func(string) string) error {
	return nil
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

var _ = Describe("Unified herdr-core (hc 0.1.20+) adapter", func() {
	It("rejects unsupported runtimes with UNSUPPORTED_RUNTIME and validates arguments before spawning hc", func() {
		ctx := context.Background()
		wsRoot, _, _, _ := setupTestWorkspace()
		loadCfg := func() (config.Config, error) {
			return testDefaultConfig(wsRoot), nil
		}
		wsMgr := workspace.NewManager(loadCfg, nil, nil)

		callCount := 0
		runner := func(_ context.Context, _ string, _ []string, _ []string) ([]byte, []byte, error) {
			callCount++
			return nil, nil, errors.New("unexpected call")
		}
		getenv := func(k string) string {
			if k == "TETHER_HC_BIN" {
				return "/custom/hc"
			}
			if k == "TETHER_HERDR_APP_BIN" {
				return "none"
			}
			return ""
		}
		rt := herdr.NewCoreRuntime(getenv, runner)
		rt.SetCoreProbe(readyCoreProbe)
		rt.SetAirlockChecker(noopAirlock)
		mgr := herdr.NewManagerWithRuntime(wsMgr, getenv, rt)

		for _, badRT := range []string{"tui", "all", "tmux", " ", " core ", "core\n"} {
			_, err := mgr.ListPanes(ctx, herdr.ListPanesInput{Runtime: badRT})
			assertHerdrErr(err, "UNSUPPORTED_RUNTIME")
			_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{Runtime: badRT, Workspace: "tether"})
			assertHerdrErr(err, "UNSUPPORTED_RUNTIME")
			_, err = mgr.ReadPane(ctx, herdr.ReadPaneInput{Runtime: badRT, Target: "t3"})
			assertHerdrErr(err, "UNSUPPORTED_RUNTIME")
			_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: badRT, Target: "t3", Input: "ls"})
			assertHerdrErr(err, "UNSUPPORTED_RUNTIME")
			_, err = mgr.ClosePane(ctx, herdr.ClosePaneInput{Runtime: badRT, Target: "t3"})
			assertHerdrErr(err, "UNSUPPORTED_RUNTIME")
		}

		_, err := mgr.ListPanes(ctx, herdr.ListPanesInput{Session: "--evil"})
		assertHerdrErr(err, "INVALID_ARGUMENTS")
		_, err = mgr.ReadPane(ctx, herdr.ReadPaneInput{Target: "--help"})
		assertHerdrErr(err, "INVALID_ARGUMENTS")
		_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether", Name: "!!!"})
		assertHerdrErr(err, "INVALID_ARGUMENTS")
		_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether", Name: "   "})
		assertHerdrErr(err, "INVALID_ARGUMENTS")
		Expect(callCount).To(Equal(0))
	})

	It("drives hc 0.1.20+ positional CLI, strict label-only visibility, env scrubbing, blocked-pane protection, and airlock takeover gating", func() {
		ctx := context.Background()
		wsRoot, realRepoDir, _, outsideDir := setupTestWorkspace()

		loadCfg := func() (config.Config, error) {
			return testDefaultConfig(wsRoot), nil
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
					{"address": "t5", "name": "c-rev-helper", "state": "live", "cwd": outsideDir, "labels": map[string]string{"subagent_pane": "1"}, "status": map[string]any{"state": "done"}},
					{"address": "t6", "name": "done-old", "state": "finished", "cwd": realRepoDir, "labels": map[string]string{"owner": "tether"}},
					{"address": "t7", "name": "c-build", "state": "live", "cwd": outsideDir, "labels": map[string]string{}},
					{"address": "t9", "name": "aq:legacy", "state": "live", "cwd": outsideDir, "labels": map[string]string{"aq:role": "old"}},
					{"address": "t10", "name": "[C] rev-123", "state": "live", "cwd": outsideDir, "labels": map[string]string{}},
					{"address": "t11", "name": "tether-ext", "state": "live", "cwd": outsideDir, "labels": map[string]string{"owner": "tether"}},
				}
				raw, _ := json.Marshal(terms)
				return raw, nil, nil

			case "run":
				return mustJSON(map[string]any{
					"address": "t8",
					"name":    "c-tether-core-job",
					"state":   "live",
					"cwd":     realRepoDir,
					"labels":  map[string]string{"owner": "tether", "subagent_pane": "1"},
					"status":  map[string]any{"state": "idle"},
				}), nil, nil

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

		GinkgoT().Setenv("HERDR_PANE_ID", "must-be-scrubbed")
		GinkgoT().Setenv("HERDR_TAB_ID", "must-be-scrubbed")
		GinkgoT().Setenv("AQUARIUM_CONTEXT", "must-be-scrubbed")

		getenv := func(k string) string {
			if k == "TETHER_HC_BIN" {
				return "/custom/hc"
			}
			if k == "TETHER_HERDR_APP_BIN" {
				return "none"
			}
			return ""
		}
		airlockLocked := false
		rt := herdr.NewCoreRuntime(getenv, runner)
		rt.SetCoreProbe(readyCoreProbe)
		rt.SetAirlockChecker(func(_ context.Context, _, _ string, _ func(string) string) error {
			if airlockLocked {
				return domain.NewError("TAKEOVER_LOCKED", "locked")
			}
			return nil
		})
		mgr := herdr.NewManagerWithRuntime(wsMgr, getenv, rt)

		coreList, err := mgr.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(coreList.Runtime).To(Equal(herdr.RuntimeCore))
		Expect(coreList.Sessions).To(HaveLen(1))
		var visibleIDs []string
		for _, p := range coreList.Panes {
			visibleIDs = append(visibleIDs, p.Target)
		}
		// Only t3 (owner=tether + inWS), t4 (inWS), t5 (subagent_pane=1), t11 (owner=tether) are visible.
		// Unlabeled c-build (t7), aq:legacy (t9), [C] rev-123 (t10), and finished t6 must stay hidden.
		Expect(visibleIDs).To(ConsistOf("t3", "t4", "t5", "t11"))

		opened, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Session:   "desktop-alt",
			Workspace: "tether",
			Name:      "core-job",
			Command:   "make build",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(opened.Target).To(Equal("t8"))
		Expect(opened.Name).To(Equal("c-tether-core-job"))
		Expect(opened.DisplayName).To(Equal("[C] tether-core-job"))
		Expect(opened.Runtime).To(Equal(herdr.RuntimeCore))
		Expect(opened.Session).To(Equal("desktop-alt"))
		Expect(opened.OwnedByTether).To(BeTrue())
		openCall := calls[len(calls)-1]
		if runtime.GOOS == "windows" {
			Expect(openCall.args).To(ContainElements("--label", "subagent_pane=1", "--label", "owner=tether", "--name", "c-tether-core-job", "--", "-NoLogo", "-NoProfile", "-Command"))
		} else {
			Expect(openCall.args).To(ContainElements("--label", "subagent_pane=1", "--label", "owner=tether", "--name", "c-tether-core-job", "--", "/bin/zsh"))
		}
		Expect(openCall.env).To(ContainElement("HC_SESSION=desktop-alt"))
		for _, kv := range openCall.env {
			Expect(strings.HasPrefix(kv, "HERDR_PANE_ID=")).To(BeFalse())
			Expect(strings.HasPrefix(kv, "HERDR_TAB_ID=")).To(BeFalse())
			Expect(strings.HasPrefix(kv, "AQUARIUM_CONTEXT=")).To(BeFalse())
		}

		_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: "t4", Input: "ls"})
		assertHerdrErr(err, "HERDR_NOT_OWNED")

		sent, err := mgr.SendPane(ctx, herdr.SendPaneInput{Target: "t3", Input: "--help", Wait: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(sent.Scrollback).NotTo(BeNil())
		Expect(sent.Scrollback.Lines).To(Equal([]string{"Selected: gemini", "ready"}))

		blockedState = true
		_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Target: "t3", Input: "y"})
		assertHerdrErr(err, "HERDR_PANE_BLOCKED")
		blockedState = false

		airlockLocked = true
		beforeLocked := len(calls)
		_, err = mgr.SendPane(ctx, herdr.SendPaneInput{Target: "t3", Input: "ls"})
		assertHerdrErr(err, "TAKEOVER_LOCKED")
		_, err = mgr.ClosePane(ctx, herdr.ClosePaneInput{Target: "t3"})
		assertHerdrErr(err, "TAKEOVER_LOCKED")
		// Only get calls should have occurred (zero send/kill calls).
		for _, c := range calls[beforeLocked:] {
			Expect(c.args[0]).To(Equal("get"))
		}
		airlockLocked = false

		beforeClose := len(calls)
		_, err = mgr.ClosePane(ctx, herdr.ClosePaneInput{Target: "t3"})
		Expect(err).NotTo(HaveOccurred())
		closeCalls := calls[beforeClose:]
		Expect(closeCalls).To(HaveLen(3))
		Expect(closeCalls[0].args[0]).To(Equal("get"))
		Expect(closeCalls[1].args[0]).To(Equal("kill"))
		Expect(closeCalls[2].args[0]).To(Equal("rm"))
	})

	It("adopts matching Herdr.app Space/Tab and performs bounded-retry non-focus rename with headless degradation", func() {
		ctx := context.Background()
		wsRoot, realRepoDir, _, _ := setupTestWorkspace()
		loadCfg := func() (config.Config, error) {
			return testDefaultConfig(wsRoot), nil
		}
		wsMgr := workspace.NewManager(loadCfg, nil, nil)

		var appCalls [][]string
		var hcRunArgs []string
		lsAttempts := 0
		waitCount := 0
		appFail := false

		runner := func(_ context.Context, bin string, args []string, _ []string) ([]byte, []byte, error) {
			if bin == "/fake/herdr-app" {
				appCalls = append(appCalls, append([]string{}, args...))
				if appFail {
					return nil, []byte("desktop not running"), errors.New("exit 1")
				}
				if args[0] == "ls" {
					lsAttempts++
					if lsAttempts < 3 {
						return mustJSON(map[string]any{
							"spaces": []map[string]any{
								{
									"id":     "sp-main",
									"folder": realRepoDir,
									"tabs":   []map[string]any{{"id": "tb-existing", "terminals": []any{}}},
								},
							},
						}), nil, nil
					}
					return mustJSON(map[string]any{
						"spaces": []map[string]any{
							{
								"id":     "sp-main",
								"folder": realRepoDir,
								"tabs": []map[string]any{
									{"id": "tb-existing", "terminals": []any{}},
									{"id": "tb-c-det", "terminals": []map[string]any{{"terminal": "t42", "pane": "pn-42"}}},
								},
							},
						},
					}), nil, nil
				}
				return []byte(`{"ok":true}`), nil, nil
			}
			hcRunArgs = append([]string{}, args...)
			return mustJSON(map[string]any{
				"address": "t42",
				"name":    "c-rev-a1b2",
				"state":   "live",
				"cwd":     realRepoDir,
				"labels":  map[string]string{"owner": "tether", "subagent_pane": "1", "herdr.space": "sp-main", "herdr.tab": "tb-c-det"},
			}), nil, nil
		}

		getenv := func(k string) string {
			switch k {
			case "TETHER_HC_BIN":
				return "/fake/hc"
			case "TETHER_HERDR_APP_BIN":
				return "/fake/herdr-app"
			default:
				return ""
			}
		}

		rt := herdr.NewCoreRuntime(getenv, runner)
		rt.SetCoreProbe(readyCoreProbe)
		rt.SetAirlockChecker(noopAirlock)
		rt.SetWaitFunc(func(_ context.Context, _ time.Duration) error {
			waitCount++
			return nil
		})
		rt.SetTabIDGenerator(func(existing map[string]struct{}) string {
			Expect(existing).To(HaveKey("tb-existing"))
			return "tb-c-det"
		})
		mgr := herdr.NewManagerWithRuntime(wsMgr, getenv, rt)

		opened, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Workspace: "tether",
			Name:      "[C] rev-a1b2",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(opened.Name).To(Equal("c-rev-a1b2"))
		Expect(opened.DisplayName).To(Equal("[C] rev-a1b2"))
		Expect(hcRunArgs).To(ContainElements("--label", "herdr.space=sp-main", "--label", "herdr.tab=tb-c-det", "--name", "c-rev-a1b2"))
		Expect(waitCount).To(Equal(1)) // lsAttempts: 1 (resolve), 2 (miss -> wait), 3 (found!)
		Expect(appCalls).To(ContainElement([]string{"do", "tab.rename", "--id", "tb-c-det", "--name", "[C] rev-a1b2"}))
		Expect(appCalls).To(ContainElement([]string{"do", "pane.rename", "--pane", "pn-42", "--name", "[C] rev-a1b2"}))

		// Headless degradation: herdr-app errors must not fail Open.
		appCalls = nil
		hcRunArgs = nil
		appFail = true
		opened2, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Workspace: "tether",
			Name:      "rev-c3d4",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(opened2.DisplayName).To(Equal("[C] rev-c3d4"))
		Expect(hcRunArgs).To(ContainElements("--label", "subagent_pane=1", "--label", "owner=tether"))
		for _, a := range hcRunArgs {
			Expect(strings.HasPrefix(a, "herdr.space=")).To(BeFalse())
		}
		Expect(appCalls).To(HaveLen(1))

		// Non-default session skips herdr-app entirely.
		appCalls = nil
		appFail = false
		_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Session:   "worker-alt",
			Workspace: "tether",
			Name:      "rev-e5f6",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(appCalls).To(BeEmpty())
	})

	It("uses resolved term.Target (address) for Read, Send (including post-send Read), and Close when addressed by name (F1)", func() {
		ctx := context.Background()
		wsRoot, realRepoDir, _, _ := setupTestWorkspace()
		loadCfg := func() (config.Config, error) {
			return testDefaultConfig(wsRoot), nil
		}
		wsMgr := workspace.NewManager(loadCfg, nil, nil)

		var calls [][]string
		runner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			calls = append(calls, append([]string{}, args...))
			switch args[0] {
			case "get":
				raw, _ := json.Marshal(map[string]any{
					"address": "t3", "name": "core-agent", "state": "live", "cwd": realRepoDir,
					"labels": map[string]string{"owner": "tether"}, "status": map[string]any{"state": "idle"},
				})
				return raw, nil, nil
			case "read":
				return []byte(`{"address":"t3","status":{"state":"done"},"text":"ok\n"}`), nil, nil
			case "send", "kill", "rm":
				return []byte(`{"ok":true}`), nil, nil
			default:
				return nil, []byte("unexpected verb"), errors.New("exit 2")
			}
		}

		getenv := func(k string) string {
			if k == "TETHER_HERDR_APP_BIN" {
				return "none"
			}
			return ""
		}
		rt := herdr.NewCoreRuntime(getenv, runner)
		rt.SetCoreProbe(readyCoreProbe)
		rt.SetAirlockChecker(noopAirlock)
		mgr := herdr.NewManagerWithRuntime(wsMgr, getenv, rt)

		readRes, err := mgr.ReadPane(ctx, herdr.ReadPaneInput{Target: "core-agent"})
		Expect(err).NotTo(HaveOccurred())
		Expect(readRes.Target).To(Equal("t3"))
		Expect(calls[1][len(calls[1])-1]).To(Equal("t3"))

		calls = nil
		sendRes, err := mgr.SendPane(ctx, herdr.SendPaneInput{Target: "core-agent", Input: "hi", Wait: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(sendRes.Target).To(Equal("t3"))
		Expect(sendRes.Scrollback).NotTo(BeNil())
		Expect(sendRes.Scrollback.Target).To(Equal("t3"))
		Expect(calls).To(HaveLen(4)) // get, send, post-send get, read
		Expect(calls[1]).To(Equal([]string{"send", "--json", "--wait", "--timeout", "25", "t3", "--", "hi"}))
		Expect(calls[2]).To(Equal([]string{"get", "--json", "t3"}))
		Expect(calls[3][len(calls[3])-1]).To(Equal("t3"))

		calls = nil
		closeRes, err := mgr.ClosePane(ctx, herdr.ClosePaneInput{Target: "core-agent"})
		Expect(err).NotTo(HaveOccurred())
		Expect(closeRes.Target).To(Equal("t3"))
		Expect(calls).To(HaveLen(3))
		Expect(calls[1]).To(Equal([]string{"kill", "--json", "t3"}))
		Expect(calls[2]).To(Equal([]string{"rm", "--json", "t3"}))
	})

	It("shares a single <=500ms deadline across Herdr.app poll and renames (F2)", func() {
		ctx := context.Background()
		wsRoot, realRepoDir, _, _ := setupTestWorkspace()
		loadCfg := func() (config.Config, error) {
			return testDefaultConfig(wsRoot), nil
		}
		wsMgr := workspace.NewManager(loadCfg, nil, nil)

		var adoptDeadlines []time.Time
		lsAttempts := 0
		before := time.Now()

		runner := func(callCtx context.Context, bin string, args []string, _ []string) ([]byte, []byte, error) {
			if bin == "/fake/herdr-app" {
				if args[0] == "ls" {
					lsAttempts++
					if lsAttempts == 1 {
						// Initial resolveSpaceAndTab call.
						return mustJSON(map[string]any{
							"spaces": []map[string]any{
								{
									"id":     "sp-main",
									"folder": realRepoDir,
									"tabs":   []map[string]any{{"id": "tb-1", "terminals": []any{}}},
								},
							},
						}), nil, nil
					}
				}
				dl, hasDL := callCtx.Deadline()
				Expect(hasDL).To(BeTrue(), "expected bounded deadline on %v", args)
				adoptDeadlines = append(adoptDeadlines, dl)
				if args[0] == "ls" {
					if lsAttempts == 2 {
						return mustJSON(map[string]any{
							"spaces": []map[string]any{
								{
									"id":     "sp-main",
									"folder": realRepoDir,
									"tabs":   []map[string]any{{"id": "tb-1", "terminals": []any{}}},
								},
							},
						}), nil, nil
					}
					return mustJSON(map[string]any{
						"spaces": []map[string]any{
							{
								"id":     "sp-main",
								"folder": realRepoDir,
								"tabs": []map[string]any{
									{"id": "tb-c-d", "terminals": []map[string]any{{"terminal": "t50", "pane": "pn-50"}}},
								},
							},
						},
					}), nil, nil
				}
				return []byte(`{"ok":true}`), nil, nil
			}
			return mustJSON(map[string]any{
				"address": "t50",
				"name":    "c-rev-d1",
				"state":   "live",
				"cwd":     realRepoDir,
				"labels":  map[string]string{"owner": "tether", "subagent_pane": "1"},
			}), nil, nil
		}

		getenv := func(k string) string {
			if k == "TETHER_HERDR_APP_BIN" {
				return "/fake/herdr-app"
			}
			return ""
		}
		rt := herdr.NewCoreRuntime(getenv, runner)
		rt.SetCoreProbe(readyCoreProbe)
		rt.SetAirlockChecker(noopAirlock)
		rt.SetWaitFunc(func(waitCtx context.Context, _ time.Duration) error {
			dl, hasDL := waitCtx.Deadline()
			Expect(hasDL).To(BeTrue())
			adoptDeadlines = append(adoptDeadlines, dl)
			return nil
		})
		rt.SetTabIDGenerator(func(map[string]struct{}) string { return "tb-c-d" })
		mgr := herdr.NewManagerWithRuntime(wsMgr, getenv, rt)

		_, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether", Name: "rev-d1"})
		Expect(err).NotTo(HaveOccurred())
		Expect(adoptDeadlines).To(HaveLen(5)) // ls(2), wait, ls(3), tab.rename, pane.rename
		firstDL := adoptDeadlines[0]
		Expect(time.Until(firstDL)).To(BeNumerically("<=", 500*time.Millisecond))
		Expect(firstDL.Sub(before)).To(BeNumerically("<=", 600*time.Millisecond))
		for _, dl := range adoptDeadlines[1:] {
			Expect(dl.Equal(firstDL)).To(BeTrue())
		}
	})

	It("matches Herdr.app Space only by exact canonical cwd or enclosing git root, never arbitrary container ancestors (F3)", func() {
		ctx := context.Background()
		wsRoot, realRepoDir, _, _ := setupTestWorkspace()
		subDir := filepath.Join(realRepoDir, "sub")
		Expect(os.MkdirAll(subDir, 0o755)).To(Succeed())

		var hcRunArgs []string
		var spacesJSON []byte
		runner := func(_ context.Context, bin string, args []string, _ []string) ([]byte, []byte, error) {
			if bin == "/fake/herdr-app" {
				if args[0] == "ls" {
					return spacesJSON, nil, nil
				}
				return []byte(`{"ok":true}`), nil, nil
			}
			hcRunArgs = append([]string{}, args...)
			return mustJSON(map[string]any{
				"address": "t60",
				"name":    "c-rev-s1",
				"state":   "live",
				"cwd":     realRepoDir,
				"labels":  map[string]string{"owner": "tether", "subagent_pane": "1"},
			}), nil, nil
		}

		getenv := func(k string) string {
			if k == "TETHER_HERDR_APP_BIN" {
				return "/fake/herdr-app"
			}
			return ""
		}
		rt := herdr.NewCoreRuntime(getenv, runner)
		rt.SetCoreProbe(readyCoreProbe)
		rt.SetAirlockChecker(noopAirlock)
		rt.SetWaitFunc(func(context.Context, time.Duration) error { return nil })
		rt.SetTabIDGenerator(func(map[string]struct{}) string { return "tb-c-s1" })

		// Case 1: Space points to workspace container root /.../ws (no .git) -> must NOT adopt /.../ws/tether.
		spacesJSON = mustJSON(map[string]any{
			"spaces": []map[string]any{
				{"id": "sp-container", "folder": wsRoot, "tabs": []any{}},
			},
		})
		hcRunArgs = nil
		_, err := rt.Open(ctx, herdr.OpenRequest{WorkspaceDir: realRepoDir, Name: "rev-s1"}, []string{wsRoot}, testDefaultConfig(wsRoot))
		Expect(err).NotTo(HaveOccurred())
		for _, a := range hcRunArgs {
			Expect(strings.HasPrefix(a, "herdr.space=")).To(BeFalse())
		}

		// Case 2: Space points to git repo root /.../ws/tether (has .git) -> MUST adopt /.../ws/tether/sub.
		spacesJSON = mustJSON(map[string]any{
			"spaces": []map[string]any{
				{"id": "sp-repo", "folder": realRepoDir, "tabs": []any{}},
			},
		})
		hcRunArgs = nil
		_, err = rt.Open(ctx, herdr.OpenRequest{WorkspaceDir: subDir, Name: "rev-s1"}, []string{wsRoot}, testDefaultConfig(wsRoot))
		Expect(err).NotTo(HaveOccurred())
		Expect(hcRunArgs).To(ContainElements("--label", "herdr.space=sp-repo", "--label", "herdr.tab=tb-c-s1"))
	})
})
