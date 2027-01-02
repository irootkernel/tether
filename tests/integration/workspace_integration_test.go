package integration_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/workspace"
)

var _ = Describe("Workspace login-shell subprocess execution and process-group timeout", func() {
	It("scrubs AQUARIUM_CONTEXT in real /bin/zsh -lc subprocesses and terminates timed-out process groups", func() {
		sandbox := newShortHome()
		wsRoot := filepath.Join(sandbox, "ws")
		repoDir := filepath.Join(wsRoot, "demo-proj")
		Expect(os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755)).To(Succeed())
		_ = os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)

		mgr := workspace.NewManager(func() (config.Config, error) {
			cfg := config.Default()
			cfg.WorkspaceRoots = wsRoot
			return cfg, nil
		}, nil, nil)

		GinkgoT().Setenv("AQUARIUM_CONTEXT", "should-be-scrubbed")
		probeCmd := `printf 'cwd=%s aq=%s' "$(pwd -P)" "${AQUARIUM_CONTEXT:-empty}"`
		sleepCmd := "sleep 10"
		if runtime.GOOS == "windows" {
			probeCmd = `Write-Output ("cwd=" + (Get-Location).Path + " aq=" + $(if ($env:AQUARIUM_CONTEXT) { $env:AQUARIUM_CONTEXT } else { "empty" }))`
			sleepCmd = "Start-Sleep -Seconds 10"
		}
		res, err := mgr.TermExec(context.Background(), workspace.TermExecInput{
			Workspace: "demo-proj",
			Command:   probeCmd,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.ExitCode).To(Equal(0))
		Expect(res.Stdout).To(ContainSubstring("aq=empty"))

		timeoutRes, err := mgr.TermExec(context.Background(), workspace.TermExecInput{
			Workspace:  "demo-proj",
			Command:    sleepCmd,
			TimeoutSec: 1,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(timeoutRes.TimedOut).To(BeTrue())
	})

	It("loads allowlisted paired use-tool skills via TETHER_AGENTS_SKILLS_ROOT and rejects symlink escapes on disk", func() {
		sandbox := newShortHome()
		aqRoot := filepath.Join(sandbox, "aq")
		agentsRoot := filepath.Join(sandbox, "agents-skills")
		Expect(os.MkdirAll(filepath.Join(aqRoot, "skills", "task-commit"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(aqRoot, "skills", "task-commit", "SKILL.md"), []byte("# Primary Commit\n"), 0o644)).To(Succeed())
		Expect(os.MkdirAll(filepath.Join(agentsRoot, "use-gaori", "references"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "use-gaori", "SKILL.md"), []byte("# Use Gaori\n"), 0o644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "use-gaori", "references", "fallbacks.md"), []byte("# Fallbacks\n"), 0o644)).To(Succeed())

		GinkgoT().Setenv("TETHER_AGENTS_SKILLS_ROOT", agentsRoot)
		mgr := workspace.NewManager(func() (config.Config, error) {
			cfg := config.Default()
			cfg.AquariumPluginRoot = aqRoot
			return cfg, nil
		}, nil, nil)

		res, err := mgr.AquariumLoad(context.Background(), workspace.AquariumLoadInput{Skill: "use-gaori"})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Content).To(ContainSubstring("# Use Gaori"))
		Expect(res.AvailableRefs).To(Equal([]string{"references/fallbacks.md"}))

		refRes, err := mgr.AquariumLoad(context.Background(), workspace.AquariumLoadInput{Skill: "use-gaori", RefPath: "references/fallbacks.md"})
		Expect(err).NotTo(HaveOccurred())
		Expect(refRes.Content).To(ContainSubstring("# Fallbacks"))

		outside := filepath.Join(sandbox, "outside-paired")
		Expect(os.MkdirAll(outside, 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(outside, "SKILL.md"), []byte("# Outside\n"), 0o644)).To(Succeed())
		if symErr := os.Symlink(outside, filepath.Join(agentsRoot, "use-escape")); symErr == nil {
			_, err = mgr.AquariumLoad(context.Background(), workspace.AquariumLoadInput{Skill: "use-escape"})
			Expect(err).To(HaveOccurred())
			de, ok := domain.AsError(err)
			Expect(ok).To(BeTrue())
			Expect(de.Code).To(Equal("AQUARIUM_UNSAFE_PATH"))
		}
	})
})
