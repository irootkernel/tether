package integration_test

import (
	"context"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/herdr"
	"tether/internal/workspace"
)

var _ = Describe("Multi-session herdr-tui 0.9.5+ and herdr-core 0.1.20+ fake binary integration", func() {
	It("preserves cross-session w1:p1 ownership isolation and unified discovery across daemon restarts", func() {
		home := newShortHome()
		wsRoot := filepath.Join(filepath.Dir(home), "ws")
		repoDir := filepath.Join(wsRoot, "tether")
		Expect(os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755)).To(Succeed())
		_ = os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)

		herdrState := filepath.Join(filepath.Dir(home), "fake-herdr-state.json")
		hcState := filepath.Join(filepath.Dir(home), "fake-hc-state.json")
		GinkgoT().Setenv("FAKE_HERDR_STATE", herdrState)
		GinkgoT().Setenv("FAKE_HERDR_SESSIONS", "work-alpha,work-beta")
		GinkgoT().Setenv("FAKE_HC_STATE", hcState)
		GinkgoT().Setenv("HERDR_PANE_ID", "must-be-scrubbed")
		GinkgoT().Setenv("AQUARIUM_CONTEXT", "must-be-scrubbed")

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

		_, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{Workspace: "tether"})
		Expect(err).To(HaveOccurred())
		de, ok := domain.AsError(err)
		Expect(ok).To(BeTrue())
		Expect(de.Code).To(Equal("HERDR_SESSION_REQUIRED"))

		alphaPane1, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
			Runtime:   "tui",
			Session:   "work-alpha",
			Workspace: "tether",
			Name:      "alpha-worker-1",
			Command:   "make test",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(alphaPane1.Target).To(Equal("w1:p1"))
		Expect(alphaPane1.WorkspaceID).To(Equal("w1"))

		alphaPane2, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
			Runtime:   "tui",
			Session:   "work-alpha",
			Workspace: "tether",
			Name:      "alpha-worker-2",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(alphaPane2.WorkspaceID).To(Equal("w1"))
		Expect(alphaPane2.Target).To(Equal("w1:p2"))

		betaPane, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
			Runtime:   "tui",
			Session:   "work-beta",
			Workspace: "tether",
			Name:      "beta-worker",
			Command:   "git status",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(betaPane.Target).To(Equal("w1:p1"))

		coreTerm, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
			Runtime:   "core",
			Workspace: "tether",
			Name:      "core-worker",
			Command:   "make build",
		})
		Expect(err).NotTo(HaveOccurred())

		unified, err := mgr1.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(unified.Runtime).To(Equal("all"))
		Expect(unified.Sessions).To(HaveLen(3))
		Expect(unified.Panes).To(HaveLen(4))

		mgr2 := herdr.NewManager(home, wsMgr, getenv, nil, nil)

		_, err = mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "tui", Session: "work-alpha", Target: alphaPane1.Target})
		Expect(err).NotTo(HaveOccurred())
		_, err = mgr2.SendPane(ctx, herdr.SendPaneInput{Runtime: "tui", Session: "work-beta", Target: betaPane.Target, Input: "line 1\nline 2", Wait: true})
		Expect(err).NotTo(HaveOccurred())
		_, err = mgr2.SendPane(ctx, herdr.SendPaneInput{Runtime: "core", Target: coreTerm.Target, Input: "go test ./...", Wait: true})
		Expect(err).NotTo(HaveOccurred())

		readCore, err := mgr2.ReadPane(ctx, herdr.ReadPaneInput{Runtime: "core", Target: coreTerm.Target})
		Expect(err).NotTo(HaveOccurred())
		Expect(readCore.OSC7501).To(Equal("running"))

		_, err = mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "tui", Session: "work-alpha", Target: alphaPane2.Target})
		Expect(err).NotTo(HaveOccurred())
		_, err = mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "tui", Session: "work-beta", Target: betaPane.Target})
		Expect(err).NotTo(HaveOccurred())
		_, err = mgr2.ClosePane(ctx, herdr.ClosePaneInput{Runtime: "core", Target: coreTerm.Target})
		Expect(err).NotTo(HaveOccurred())
	})
})
