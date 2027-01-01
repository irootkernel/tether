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
	"tether/internal/domain"
	"tether/internal/herdr"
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

	It("rejects out-of-root NTFS junctions and Developer-Mode symlinks across FSRead, FSEdit, TermExec, and herdr.OpenPane", func() {
		sandbox := newShortHome()
		wsMgr := newWindowsWorkspaceManager(sandbox)
		wsRoot := filepath.Join(sandbox, "ws")
		repoDir := filepath.Join(wsRoot, "demo-proj")

		outsideDir := filepath.Join(sandbox, "outside-secret")
		Expect(os.MkdirAll(outsideDir, 0o755)).To(Succeed())
		secretFile := filepath.Join(outsideDir, "secret.txt")
		secretOriginal := []byte("top-secret-original\n")
		Expect(os.WriteFile(secretFile, secretOriginal, 0o600)).To(Succeed())

		// Unprivileged NTFS directory junctions (both child inside repo and direct entry under workspace_roots).
		repoJunction := filepath.Join(repoDir, "junction")
		rootJunction := filepath.Join(wsRoot, "root-junction")
		for _, j := range []struct {
			link   string
			target string
		}{
			{repoJunction, outsideDir},
			{rootJunction, outsideDir},
		} {
			cmd := exec.Command("cmd.exe", "/c", "mklink", "/J", j.link, j.target)
			out, runErr := cmd.CombinedOutput()
			Expect(runErr).NotTo(HaveOccurred(), "mklink /J %s -> %s failed: %s", j.link, j.target, string(out))
			linkPath := j.link
			DeferCleanup(func() { _ = os.Remove(linkPath) })
		}

		// Developer-Mode symlinks (directory inside repo, directory directly under workspace_roots, and file symlink).
		repoSymlink := filepath.Join(repoDir, "symlink")
		rootSymlink := filepath.Join(wsRoot, "root-symlink")
		fileSymlink := filepath.Join(repoDir, "secret-symlink.txt")
		GinkgoWriter.Printf(
			"creating Windows Developer-Mode symlinks: repo=%s root=%s file=%s -> %s\n",
			repoSymlink, rootSymlink, fileSymlink, outsideDir,
		)
		Expect(os.Symlink(outsideDir, repoSymlink)).To(
			Succeed(),
			"os.Symlink(%s -> %s) failed: ensure Windows 11 Developer Mode (AllowDevelopmentWithoutDevLicense=1) or SeCreateSymbolicLinkPrivilege is enabled",
			repoSymlink, outsideDir,
		)
		DeferCleanup(func() { _ = os.Remove(repoSymlink) })

		Expect(os.Symlink(outsideDir, rootSymlink)).To(
			Succeed(),
			"os.Symlink(%s -> %s) failed: ensure Windows 11 Developer Mode (AllowDevelopmentWithoutDevLicense=1) or SeCreateSymbolicLinkPrivilege is enabled",
			rootSymlink, outsideDir,
		)
		DeferCleanup(func() { _ = os.Remove(rootSymlink) })

		Expect(os.Symlink(secretFile, fileSymlink)).To(
			Succeed(),
			"os.Symlink(%s -> %s) failed: ensure Windows 11 Developer Mode (AllowDevelopmentWithoutDevLicense=1) or SeCreateSymbolicLinkPrivilege is enabled",
			fileSymlink, secretFile,
		)
		DeferCleanup(func() { _ = os.Remove(fileSymlink) })

		assertOutsideRoots := func(err error, desc string) {
			GinkgoHelper()
			Expect(err).To(HaveOccurred(), desc)
			derr, ok := domain.AsError(err)
			Expect(ok).To(BeTrue(), "%s: expected *domain.Error, got %T (%v)", desc, err, err)
			Expect(derr.Code).To(Equal("WORKSPACE_OUTSIDE_ROOTS"), "%s: err=%v", desc, err)
		}

		// 1. FSRead must reject traversal through junctions and symlinks (directory and file).
		for _, tc := range []struct {
			ws  string
			rel string
		}{
			{"demo-proj", "junction/secret.txt"},
			{"demo-proj", "symlink/secret.txt"},
			{"demo-proj", "secret-symlink.txt"},
			{"root-junction", "secret.txt"},
			{"root-symlink", "secret.txt"},
		} {
			_, err := wsMgr.FSRead(context.Background(), workspace.FSReadInput{
				Workspace: tc.ws,
				RelPath:   tc.rel,
			})
			assertOutsideRoots(err, "FSRead "+tc.ws+" -> "+tc.rel)
		}

		// 2. FSEdit must reject overwrites and creations through junctions and symlinks, leaving secret.txt untouched.
		for _, tc := range []struct {
			ws     string
			rel    string
			create bool
		}{
			{"demo-proj", "junction/secret.txt", false},
			{"demo-proj", "symlink/secret.txt", false},
			{"demo-proj", "secret-symlink.txt", false},
			{"demo-proj", "junction/created.txt", true},
			{"demo-proj", "symlink/created.txt", true},
			{"root-junction", "secret.txt", false},
			{"root-symlink", "secret.txt", false},
		} {
			_, err := wsMgr.FSEdit(context.Background(), workspace.FSEditInput{
				Workspace:   tc.ws,
				RelPath:     tc.rel,
				Target:      "top-secret-original",
				Replacement: "tampered",
				Create:      tc.create,
			})
			assertOutsideRoots(err, "FSEdit "+tc.ws+" -> "+tc.rel)
		}
		gotSecret, readErr := os.ReadFile(secretFile)
		Expect(readErr).NotTo(HaveOccurred())
		Expect(gotSecret).To(Equal(secretOriginal), "out-of-root secret.txt bytes must remain unchanged after rejected FSEdit attempts")
		_, statErr := os.Stat(filepath.Join(outsideDir, "created.txt"))
		Expect(os.IsNotExist(statErr)).To(BeTrue(), "rejected FSEdit create must not create files outside workspace_roots")

		// 3. TermExec must reject workspace selectors resolving through junctions or symlinks without invoking the runner.
		termCalls := 0
		wsMgr.SetCommandRunner(func(context.Context, workspace.ExecRequest) (workspace.ExecResult, error) {
			termCalls++
			return workspace.ExecResult{}, nil
		})
		escapeWorkspaces := []string{
			"demo-proj/junction",
			"demo-proj/symlink",
			"root-junction",
			"root-symlink",
			repoJunction,
			repoSymlink,
		}
		for _, sel := range escapeWorkspaces {
			_, err := wsMgr.TermExec(context.Background(), workspace.TermExecInput{
				Workspace:  sel,
				Command:    "Write-Output escaped",
				TimeoutSec: 5,
			})
			assertOutsideRoots(err, "TermExec workspace="+sel)
		}
		Expect(termCalls).To(Equal(0), "TermExec runner must never execute for out-of-root junction/symlink workspaces")

		// 4. herdr.OpenPane must reject workspace selectors resolving through junctions or symlinks with hcCalls == 0.
		hcCalls := 0
		herdrMgr := herdr.NewManager(wsMgr, os.Getenv, func(context.Context, string, []string, []string) ([]byte, []byte, error) {
			hcCalls++
			return nil, nil, nil
		})
		for _, sel := range escapeWorkspaces {
			_, err := herdrMgr.OpenPane(context.Background(), herdr.OpenPaneInput{
				Workspace: sel,
				Name:      "c-co-escape",
			})
			assertOutsideRoots(err, "herdr.OpenPane workspace="+sel)
		}
		Expect(hcCalls).To(Equal(0), "fake hc runner must never be invoked for out-of-root junction/symlink workspaces")
	})

	It("reaps surviving hidden grandchildren on normal shell exit via close-on-exit Job Object", func() {
		sandbox := newShortHome()
		mgr := newWindowsWorkspaceManager(sandbox)
		lockDir := filepath.Join(sandbox, "ws", "demo-proj", "lock-check")
		Expect(os.MkdirAll(lockDir, 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(lockDir, "probe.txt"), []byte("held-during-exec\n"), 0o644)).To(Succeed())

		res, err := mgr.TermExec(context.Background(), workspace.TermExecInput{
			Workspace: "demo-proj",
			Command: `$psi = [System.Diagnostics.ProcessStartInfo]::new('powershell.exe', '-NoProfile -Command "Start-Sleep -Seconds 30"'); ` +
				`$psi.WorkingDirectory = (Join-Path (Get-Location) 'lock-check'); ` +
				`$psi.UseShellExecute = $false; ` +
				`$psi.CreateNoWindow = $true; ` +
				`$psi.RedirectStandardOutput = $false; ` +
				`$psi.RedirectStandardError = $false; ` +
				`$psi.RedirectStandardInput = $false; ` +
				`$p = [System.Diagnostics.Process]::Start($psi); ` +
				`Write-Output $p.Id`,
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

		// Confirm zero leaked directory handles remain after Job Object close-on-exit reaping.
		Expect(os.RemoveAll(lockDir)).To(Succeed(), "leaked directory lock prevented removing %s after shell exit", lockDir)
		Expect(os.RemoveAll(sandbox)).To(Succeed(), "leaked directory lock prevented removing sandbox %s after shell exit", sandbox)
	})

	It("reaps surviving hidden grandchildren on TermExec timeout via TerminateJobObject", func() {
		sandbox := newShortHome()
		mgr := newWindowsWorkspaceManager(sandbox)
		pidFile := filepath.Join(sandbox, "gp.pid")
		escapedPIDFile := strings.ReplaceAll(pidFile, "'", "''")

		res, err := mgr.TermExec(context.Background(), workspace.TermExecInput{
			Workspace: "demo-proj",
			Command: `$psi = [System.Diagnostics.ProcessStartInfo]::new('powershell.exe', '-NoProfile -Command "Start-Sleep -Seconds 30"'); ` +
				`$psi.UseShellExecute = $false; ` +
				`$psi.CreateNoWindow = $true; ` +
				`$psi.RedirectStandardOutput = $false; ` +
				`$psi.RedirectStandardError = $false; ` +
				`$psi.RedirectStandardInput = $false; ` +
				`$p = [System.Diagnostics.Process]::Start($psi); ` +
				`[System.IO.File]::WriteAllText('` + escapedPIDFile + `', [string]$p.Id); ` +
				`Start-Sleep -Seconds 30`,
			TimeoutSec: 5,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.TimedOut).To(BeTrue(), "stdout=%q stderr=%q", res.Stdout, res.Stderr)

		rawPID, readErr := os.ReadFile(pidFile)
		Expect(readErr).NotTo(HaveOccurred())
		grandchildPID, parseErr := strconv.Atoi(strings.TrimSpace(string(rawPID)))
		Expect(parseErr).NotTo(HaveOccurred(), "pidFile=%q", string(rawPID))
		Expect(grandchildPID).To(BeNumerically(">", 0))

		Eventually(func() bool {
			return isWindowsProcessGone(uint32(grandchildPID))
		}, 3*time.Second, 25*time.Millisecond).Should(BeTrue(), "hidden grandchild PID %d remained alive after TermExec timeout", grandchildPID)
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
