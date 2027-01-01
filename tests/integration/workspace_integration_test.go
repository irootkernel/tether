package integration_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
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
})
