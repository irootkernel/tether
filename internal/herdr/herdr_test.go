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

var _ = Describe("Unified herdr-core (hc 0.1.20+) adapter", func() {
	It("rejects unsupported runtimes with UNSUPPORTED_RUNTIME and validates arguments before spawning hc", func() {
		ctx := context.Background()
		wsRoot, _, _, _ := setupTestWorkspace()
		loadCfg := func() (config.Config, error) {
			cfg := config.Default()
			cfg.WorkspaceRoots = wsRoot
			return cfg, nil
		}
		wsMgr := workspace.NewManager(loadCfg, nil, nil)

		callCount := 0
		runner := func(_ context.Context, _ string, _ []string, _ []string) ([]byte, []byte, error) {
			callCount++
			return nil, nil, errors.New("unexpected call")
		}
		mgr := herdr.NewManager(wsMgr, func(string) string { return "/custom/hc" }, runner)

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
		_, err = mgr.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether", Name: "Bad Name!"})
		assertHerdrErr(err, "INVALID_ARGUMENTS")
		Expect(callCount).To(Equal(0))
	})

	It("drives hc 0.1.20+ positional CLI, HC_SESSION routing, env scrubbing, blocked-pane protection, and owner=tether isolation", func() {
		ctx := context.Background()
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

		GinkgoT().Setenv("HERDR_PANE_ID", "must-be-scrubbed")
		GinkgoT().Setenv("HERDR_TAB_ID", "must-be-scrubbed")
		GinkgoT().Setenv("AQUARIUM_CONTEXT", "must-be-scrubbed")

		mgr := herdr.NewManager(wsMgr, func(k string) string {
			if k == "TETHER_HC_BIN" {
				return "/custom/hc"
			}
			return ""
		}, runner)

		coreList, err := mgr.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(coreList.Runtime).To(Equal(herdr.RuntimeCore))
		Expect(coreList.Sessions).To(HaveLen(1))
		Expect(coreList.Panes).To(HaveLen(3))

		opened, err := mgr.OpenPane(ctx, herdr.OpenPaneInput{
			Session:   "desktop-alt",
			Workspace: "tether",
			Name:      "core-job",
			Command:   "make build",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(opened.Target).To(Equal("t8"))
		Expect(opened.Runtime).To(Equal(herdr.RuntimeCore))
		Expect(opened.Session).To(Equal("desktop-alt"))
		Expect(opened.OwnedByTether).To(BeTrue())
		openCall := calls[len(calls)-1]
		Expect(openCall.args).To(ContainElements("--", "/bin/zsh"))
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

		beforeClose := len(calls)
		_, err = mgr.ClosePane(ctx, herdr.ClosePaneInput{Target: "t3"})
		Expect(err).NotTo(HaveOccurred())
		closeCalls := calls[beforeClose:]
		Expect(closeCalls).To(HaveLen(3))
		Expect(closeCalls[0].args[0]).To(Equal("get"))
		Expect(closeCalls[1].args[0]).To(Equal("kill"))
		Expect(closeCalls[2].args[0]).To(Equal("rm"))
	})
})
