//go:build windows

package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/windows"

	"tether/internal/config"
)

func testCurrentUserAndSystemSIDs() (*windows.SID, *windows.SID) {
	GinkgoHelper()
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	Expect(err).NotTo(HaveOccurred())
	Expect(tu).NotTo(BeNil())
	Expect(tu.User.Sid).NotTo(BeNil())
	sysSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	Expect(err).NotTo(HaveOccurred())
	return tu.User.Sid, sysSID
}

var _ = Describe("Windows Named Pipe naming, NTFS Protected DACLs, owner SIDs, and path guards", func() {
	It("computes deterministic Named Pipe paths and doctor summaries", func() {
		homeA := `C:\Users\Demo\.root-kernel\tether`
		homeB := `c:\users\demo\.root-kernel\tether\`

		pipeA := config.SocketPath(homeA)
		pipeB := config.SocketPath(homeB)
		Expect(pipeA).To(Equal(pipeB))
		Expect(pipeA).To(HavePrefix(`\\.\pipe\tether-`))
		Expect(len(pipeA)).To(Equal(len(`\\.\pipe\tether-`) + 16))

		other := config.SocketPath(`C:\Users\Other\.root-kernel\tether`)
		Expect(other).NotTo(Equal(pipeA))

		gotPipe, n, err := config.ValidateSocketBudget(homeA)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotPipe).To(Equal(pipeA))
		Expect(n).To(Equal(len(pipeA)))

		_, _, err = config.ValidateSocketBudget(`relative\tether`)
		Expect(err).To(HaveOccurred())

		ok, summary, remediation := config.SocketBudgetDoctorSummary(homeA)
		Expect(ok).To(BeTrue())
		Expect(summary).To(ContainSubstring(pipeA))
		Expect(remediation).To(BeEmpty())

		Expect(config.StatePermissionsDoctorSummary(true)).To(ContainSubstring("Protected DACL"))
		Expect(config.StatePermissionsDoctorRemediation(homeA)).To(ContainSubstring(homeA))
	})

	It("verifies owner SIDs against current user and Local SYSTEM only", func() {
		userSID, systemSID := testCurrentUserAndSystemSIDs()
		worldSID, err := windows.CreateWellKnownSid(windows.WinWorldSid)
		Expect(err).NotTo(HaveOccurred())
		usersSID, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
		Expect(err).NotTo(HaveOccurred())

		Expect(config.VerifyOwnerSID(userSID, userSID, systemSID)).To(Succeed())
		Expect(config.VerifyOwnerSID(systemSID, userSID, systemSID)).To(Succeed())
		Expect(config.VerifyOwnerSID(worldSID, userSID, systemSID)).To(HaveOccurred())
		Expect(config.VerifyOwnerSID(usersSID, userSID, systemSID)).To(HaveOccurred())
		Expect(config.VerifyOwnerSID(nil, userSID, systemSID)).To(HaveOccurred())
	})

	It("enforces Protected DACLs and owner checks across state directories and secret files", func() {
		base := GinkgoT().TempDir()
		home := filepath.Join(base, "tether-home")

		// Absent home passes read-only verification without creating files.
		Expect(config.VerifyHomeReadOnly(home)).To(Succeed())
		_, statErr := os.Lstat(home)
		Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())

		Expect(config.EnsureHomeDirs(home, "run", "logs", "logs/rooms", "oauth", "state")).To(Succeed())

		cfgPath := config.ConfigPath(home)
		Expect(config.CreateFileExclusive0600(cfgPath, []byte("funnel_port: 8443\n"))).To(Succeed())
		Expect(errors.Is(config.CreateFileExclusive0600(cfgPath, []byte("dup")), os.ErrExist)).To(BeTrue())

		Expect(config.VerifySecretFileReadOnly(cfgPath)).To(Succeed())
		Expect(errors.Is(config.VerifySecretFileReadOnly(filepath.Join(home, "missing.json")), os.ErrNotExist)).To(BeTrue())

		oauthClientPath := config.OAuthClientPath(home)
		Expect(config.WriteFileAtomic0600(oauthClientPath, []byte(`{"client_id":"abc"}`))).To(Succeed())
		Expect(config.VerifySecretFileReadOnly(oauthClientPath)).To(Succeed())
		userSID, _ := testCurrentUserAndSystemSIDs()
		oauthSD, err := windows.GetNamedSecurityInfo(
			oauthClientPath,
			windows.SE_FILE_OBJECT,
			windows.OWNER_SECURITY_INFORMATION,
		)
		Expect(err).NotTo(HaveOccurred())
		Expect(oauthSD).NotTo(BeNil())
		oauthOwnerSID, _, err := oauthSD.Owner()
		Expect(err).NotTo(HaveOccurred())
		Expect(oauthOwnerSID).NotTo(BeNil())
		Expect(oauthOwnerSID.Equals(userSID)).To(BeTrue())
		runtime.KeepAlive(oauthSD)

		auditFile, err := config.OpenFileAppend0600(config.AuditLogPath(home))
		Expect(err).NotTo(HaveOccurred())
		_, err = auditFile.WriteString("{\"event\":\"ok\"}\n")
		Expect(err).NotTo(HaveOccurred())
		Expect(auditFile.Close()).To(Succeed())

		lockFile, err := config.OpenLockFile0600(config.LockPath(home))
		Expect(err).NotTo(HaveOccurred())
		Expect(lockFile.Close()).To(Succeed())

		Expect(config.VerifyHomeReadOnly(home)).To(Succeed())

		// Granting Everyone (WD) access must fail read-only verification closed.
		sdEveryone, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;WD)")
		Expect(err).NotTo(HaveOccurred())
		daclEveryone, _, err := sdEveryone.DACL()
		Expect(err).NotTo(HaveOccurred())
		Expect(daclEveryone).NotTo(BeNil())
		Expect(windows.SetNamedSecurityInfo(
			cfgPath,
			windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
			nil, nil, daclEveryone, nil,
		)).To(Succeed())
		Expect(config.VerifySecretFileReadOnly(cfgPath)).To(HaveOccurred())
		Expect(config.VerifyHomeReadOnly(home)).To(HaveOccurred())

		// Re-securing via WriteFileAtomic0600 restores passing verification.
		Expect(config.WriteFileAtomic0600(cfgPath, []byte("funnel_port: 8443\n"))).To(Succeed())
		Expect(config.VerifyHomeReadOnly(home)).To(Succeed())

		// Re-enabling inheritance (unprotected DACL) must also fail closed.
		sdUnprotected, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;SY)(A;;GA;;;" + userSID.String() + ")")
		Expect(err).NotTo(HaveOccurred())
		daclUnprotected, _, err := sdUnprotected.DACL()
		Expect(err).NotTo(HaveOccurred())
		Expect(daclUnprotected).NotTo(BeNil())
		Expect(windows.SetNamedSecurityInfo(
			cfgPath,
			windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION,
			nil, nil, daclUnprotected, nil,
		)).To(Succeed())
		Expect(config.VerifySecretFileReadOnly(cfgPath)).To(HaveOccurred())
	})

	It("preserves an existing target file's tighter Protected DACL during WriteFileAtomicPerm", func() {
		dir := GinkgoT().TempDir()
		targetPath := filepath.Join(dir, "protected-edit.txt")

		Expect(config.WriteFileAtomic0600(targetPath, []byte("initial-secret\n"))).To(Succeed())
		Expect(config.VerifySecretFileReadOnly(targetPath)).To(Succeed())

		Expect(config.WriteFileAtomicPerm(targetPath, []byte("updated-secret\n"), 0o644)).To(Succeed())

		got, err := os.ReadFile(targetPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(got)).To(Equal("updated-secret\n"))
		Expect(config.VerifySecretFileReadOnly(targetPath)).To(Succeed())
	})

	It("resolves canonical paths, enforces case-insensitive root boundaries, and classifies filesystem roots", func() {
		base := GinkgoT().TempDir()
		realDir := filepath.Join(base, "real-dir")
		Expect(os.MkdirAll(realDir, 0o755)).To(Succeed())

		resolved, err := config.ResolveRealPath(realDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(resolved).NotTo(HavePrefix(`\\?\`))

		_, err = config.ResolveRealPath(filepath.Join(base, "does-not-exist"))
		Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue())

		isReparse, err := config.IsReparseOrSymlink(realDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(isReparse).To(BeFalse())

		_, err = config.IsReparseOrSymlink(filepath.Join(base, "missing"))
		Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue())

		roots := []string{`C:\Foo`}
		Expect(config.IsWithinRoots(`c:\foo`, roots)).To(BeTrue())
		Expect(config.IsWithinRoots(`c:\FOO\sub\file.txt`, roots)).To(BeTrue())
		Expect(config.IsWithinRoots(`C:\foo2\file.txt`, roots)).To(BeFalse())
		Expect(config.SamePath(`C:\Foo\Bar\`, `c:\foo\bar`)).To(BeTrue())

		for _, root := range []string{`C:\`, `\`, `C:`, `\\server\share`, `\\server\share\`, `\\server`} {
			Expect(config.IsFilesystemRoot(root)).To(BeTrue(), "root=%q", root)
		}
		for _, nonRoot := range []string{`C:\Users`, `C:\Users\demo`, `\\server\share\projects`} {
			Expect(config.IsFilesystemRoot(nonRoot)).To(BeFalse(), "nonRoot=%q", nonRoot)
		}

		hasAppData := false
		for _, sub := range config.SensitiveHomeSubdirs() {
			if strings.EqualFold(sub, "AppData") {
				hasAppData = true
			}
		}
		Expect(hasAppData).To(BeTrue())
	})
})
