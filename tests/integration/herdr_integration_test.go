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

var _ = Describe("Unified herdr-core (hc 0.1.20+) fake binary integration", func() {
	It("preserves owner=tether isolation across daemon restarts, enforces core probe & airlock locks, scrubs caller env, and rejects legacy runtimes", func() {
		home := newShortHome()
		sandbox := filepath.Dir(home)
		wsRoot := filepath.Join(sandbox, "ws")
		repoDir := filepath.Join(wsRoot, "tether")
		Expect(os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755)).To(Succeed())
		_ = os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)

		hcSock := startMockCoreSocket(sandbox)
		airlockHome := filepath.Join(sandbox, "airlock")
		hcState := filepath.Join(sandbox, "fake-hc-state.json")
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
			case "TETHER_HC_BIN":
				return fakeHCBin
			case "HC_SOCKET":
				return hcSock
			case "TETHER_HERDR_APP_BIN":
				return "none"
			case "AIRLOCK_HOME":
				return airlockHome
			default:
				return ""
			}
		}

		mgr1 := herdr.NewManager(wsMgr, getenv, nil)
		ctx := context.Background()

		for _, badRT := range []string{"tui", "all"} {
			_, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{Runtime: badRT, Workspace: "tether"})
			Expect(err).To(HaveOccurred())
			de, ok := domain.AsError(err)
			Expect(ok).To(BeTrue())
			Expect(de.Code).To(Equal("UNSUPPORTED_RUNTIME"))
		}

		// Offline Core socket fails closed with HERDR_CORE_UNAVAILABLE without spawning hc.
		offlineMgr := herdr.NewManager(wsMgr, func(k string) string {
			if k == "HC_SOCKET" {
				return filepath.Join(sandbox, "nonexistent.sock")
			}
			return getenv(k)
		}, nil)
		_, err := offlineMgr.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).To(HaveOccurred())
		de, ok := domain.AsError(err)
		Expect(ok).To(BeTrue())
		Expect(de.Code).To(Equal("HERDR_CORE_UNAVAILABLE"))

		coreTerm, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
			Workspace: "tether",
			Name:      "core-worker",
			Command:   "make build",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(coreTerm.Runtime).To(Equal(herdr.RuntimeCore))
		Expect(coreTerm.Name).To(Equal("c-tether-core-worker"))
		Expect(coreTerm.DisplayName).To(Equal("[C] tether-core-worker"))
		Expect(coreTerm.Labels["subagent_pane"]).To(Equal("1"))
		Expect(coreTerm.OwnedByTether).To(BeTrue())

		listed, err := mgr1.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(listed.Runtime).To(Equal(herdr.RuntimeCore))
		Expect(listed.Sessions).To(HaveLen(1))
		Expect(listed.Panes).To(HaveLen(1))

		mgr2 := herdr.NewManager(wsMgr, getenv, nil)

		_, err = mgr2.SendPane(ctx, herdr.SendPaneInput{Target: coreTerm.Target, Input: "go test ./...", Wait: true})
		Expect(err).NotTo(HaveOccurred())

		readCore, err := mgr2.ReadPane(ctx, herdr.ReadPaneInput{Target: coreTerm.Target})
		Expect(err).NotTo(HaveOccurred())
		Expect(readCore.OSC7501).To(Equal("running"))

		// Advisory Airlock takeover lock blocks SendPane and ClosePane.
		lockedAirlockHome := filepath.Join(sandbox, "airlock-locked")
		startMockAirlockServer(lockedAirlockHome, true)
		lockedMgr := herdr.NewManager(wsMgr, func(k string) string {
			if k == "AIRLOCK_HOME" {
				return lockedAirlockHome
			}
			return getenv(k)
		}, nil)
		_, err = lockedMgr.SendPane(ctx, herdr.SendPaneInput{Target: coreTerm.Target, Input: "should-block"})
		Expect(err).To(HaveOccurred())
		de, ok = domain.AsError(err)
		Expect(ok).To(BeTrue())
		Expect(de.Code).To(Equal("TAKEOVER_LOCKED"))
		_, err = lockedMgr.ClosePane(ctx, herdr.ClosePaneInput{Target: coreTerm.Target})
		Expect(err).To(HaveOccurred())
		de, ok = domain.AsError(err)
		Expect(ok).To(BeTrue())
		Expect(de.Code).To(Equal("TAKEOVER_LOCKED"))

		_, err = mgr2.ClosePane(ctx, herdr.ClosePaneInput{Target: coreTerm.Target})
		Expect(err).NotTo(HaveOccurred())

		afterClose, err := mgr2.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(afterClose.Panes).To(BeEmpty())
	})
})
