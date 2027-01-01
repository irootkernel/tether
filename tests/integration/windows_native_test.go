//go:build windows

package integration_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/windows"

	"tether/internal/config"
	"tether/internal/workspace"
)

func isWindowsProcessGone(pid uint32) bool {
	const stillActive uint32 = 259
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return true
	}
	var code uint32
	getErr := windows.GetExitCodeProcess(h, &code)
	_ = windows.CloseHandle(h)
	return getErr == nil && code != stillActive
}

func newWindowsWorkspaceManager(sandbox string) *workspace.Manager {
	GinkgoHelper()
	wsRoot := filepath.Join(sandbox, "ws")
	repoDir := filepath.Join(wsRoot, "demo-proj")
	Expect(os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(repoDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)).To(Succeed())

	return workspace.NewManager(func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		return cfg, nil
	}, nil, nil)
}

var _ = Describe("Windows native NTFS junction detection and Job Object TermExec containment", func() {
	It("detects NTFS junctions created via mklink /J and resolves their canonical target", func() {
		sandbox := newShortHome()
		realDir := filepath.Join(sandbox, "real-dir")
		Expect(os.MkdirAll(realDir, 0o755)).To(Succeed())

		resolved, err := config.ResolveRealPath(realDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(resolved).NotTo(HavePrefix(`\\?\`))

		junctionPath := filepath.Join(sandbox, "junction-dir")
		cmd := exec.Command("cmd.exe", "/c", "mklink", "/J", junctionPath, realDir)
		out, runErr := cmd.CombinedOutput()
		Expect(runErr).NotTo(HaveOccurred(), "mklink /J failed: %s", string(out))
		DeferCleanup(func() { _ = os.Remove(junctionPath) })

		gotReparse, err := config.IsReparseOrSymlink(junctionPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotReparse).To(BeTrue())

		gotTarget, err := config.ResolveRealPath(junctionPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(config.SamePath(gotTarget, resolved)).To(BeTrue(), "ResolveRealPath(%q) = %q, want %q", junctionPath, gotTarget, resolved)
	})

	It("reaps surviving hidden grandchildren on normal shell exit via close-on-exit Job Object", func() {
		sandbox := newShortHome()
		mgr := newWindowsWorkspaceManager(sandbox)

		res, err := mgr.TermExec(context.Background(), workspace.TermExecInput{
			Workspace:  "demo-proj",
			Command:    `$p = Start-Process -FilePath powershell.exe -ArgumentList '-NoProfile','-Command','Start-Sleep -Seconds 30' -WindowStyle Hidden -PassThru; Write-Output $p.Id`,
			TimeoutSec: 15,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.TimedOut).To(BeFalse())
		Expect(res.ExitCode).To(Equal(0), "stderr=%q", res.Stderr)

		grandchildPID, err := strconv.Atoi(strings.TrimSpace(res.Stdout))
		Expect(err).NotTo(HaveOccurred(), "stdout=%q", res.Stdout)
		Expect(grandchildPID).To(BeNumerically(">", 0))

		Eventually(func() bool {
			return isWindowsProcessGone(uint32(grandchildPID))
		}, 2*time.Second, 25*time.Millisecond).Should(BeTrue(), "hidden grandchild PID %d remained alive after shell exit", grandchildPID)
	})

	It("reaps surviving stdout-holding grandchildren immediately on shell exit without timing out", func() {
		sandbox := newShortHome()
		mgr := newWindowsWorkspaceManager(sandbox)

		res, err := mgr.TermExec(context.Background(), workspace.TermExecInput{
			Workspace:  "demo-proj",
			Command:    `$p = Start-Process -FilePath powershell.exe -ArgumentList '-NoProfile','-Command','Start-Sleep -Seconds 30' -NoNewWindow -PassThru; Write-Output $p.Id`,
			TimeoutSec: 10,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.TimedOut).To(BeFalse())
		Expect(res.ExitCode).To(Equal(0), "stderr=%q", res.Stderr)

		grandchildPID, err := strconv.Atoi(strings.TrimSpace(res.Stdout))
		Expect(err).NotTo(HaveOccurred(), "stdout=%q", res.Stdout)
		Expect(grandchildPID).To(BeNumerically(">", 0))

		Eventually(func() bool {
			return isWindowsProcessGone(uint32(grandchildPID))
		}, 2*time.Second, 25*time.Millisecond).Should(BeTrue(), "stdout-holding grandchild PID %d remained alive after shell exit", grandchildPID)
	})

	It("preserves native non-zero exit codes >= 2 from PowerShell TermExec", func() {
		sandbox := newShortHome()
		mgr := newWindowsWorkspaceManager(sandbox)

		res, err := mgr.TermExec(context.Background(), workspace.TermExecInput{
			Workspace:  "demo-proj",
			Command:    `cmd /c exit 5`,
			TimeoutSec: 15,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.TimedOut).To(BeFalse())
		Expect(res.ExitCode).To(Equal(5), "stdout=%q stderr=%q", res.Stdout, res.Stderr)
	})
})
