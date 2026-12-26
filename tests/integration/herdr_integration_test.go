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
	It("preserves owner=tether isolation across daemon restarts, scrubs caller env, and rejects legacy runtimes", func() {
		home := newShortHome()
		wsRoot := filepath.Join(filepath.Dir(home), "ws")
		repoDir := filepath.Join(wsRoot, "tether")
		Expect(os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755)).To(Succeed())
		_ = os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)

		hcState := filepath.Join(filepath.Dir(home), "fake-hc-state.json")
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
			if k == "TETHER_HC_BIN" {
				return fakeHCBin
			}
			return ""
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

		coreTerm, err := mgr1.OpenPane(ctx, herdr.OpenPaneInput{
			Workspace: "tether",
			Name:      "core-worker",
			Command:   "make build",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(coreTerm.Runtime).To(Equal(herdr.RuntimeCore))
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

		_, err = mgr2.ClosePane(ctx, herdr.ClosePaneInput{Target: coreTerm.Target})
		Expect(err).NotTo(HaveOccurred())

		afterClose, err := mgr2.ListPanes(ctx, herdr.ListPanesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(afterClose.Panes).To(BeEmpty())
	})
})
