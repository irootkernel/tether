package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestIntegration(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Local-Boundary Integration Suite")
}

var (
	suiteBinDir  string
	fakeHerdrBin string
	fakeHCBin    string
	anyFailed    bool
)

var _ = BeforeSuite(func() {
	var err error
	suiteBinDir, err = os.MkdirTemp("/tmp", "tt-intbin-*")
	Expect(err).NotTo(HaveOccurred())

	fakeHerdrBin = filepath.Join(suiteBinDir, "fake-herdr")
	fakeHCBin = filepath.Join(suiteBinDir, "fake-hc")

	for _, target := range []struct {
		out string
		pkg string
	}{
		{fakeHerdrBin, "./fakebins/herdr"},
		{fakeHCBin, "./fakebins/hc"},
	} {
		cmd := exec.Command("go", "build", "-trimpath", "-o", target.out, target.pkg)
		out, buildErr := cmd.CombinedOutput()
		Expect(buildErr).NotTo(HaveOccurred(), "build %s failed:\n%s", target.pkg, string(out))
	}
})

var _ = AfterSuite(func() {
	if suiteBinDir == "" {
		return
	}
	if anyFailed {
		_, _ = fmt.Fprintf(GinkgoWriter, "preserved_suite_bins=%s status=failed\n", suiteBinDir)
		return
	}
	makeWritableRecursive(suiteBinDir)
	_ = os.RemoveAll(suiteBinDir)
})

func makeWritableRecursive(root string) {
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(p, 0o700)
		} else {
			_ = os.Chmod(p, 0o600)
		}
		return nil
	})
}

func newShortHome() string {
	GinkgoHelper()
	base, err := os.MkdirTemp("/tmp", "tt-i-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() {
		if CurrentSpecReport().Failed() {
			anyFailed = true
			_, _ = fmt.Fprintf(GinkgoWriter, "preserved_scratch=%s spec=%q\n", base, CurrentSpecReport().FullText())
			return
		}
		makeWritableRecursive(base)
		_ = os.RemoveAll(base)
	})
	return filepath.Join(base, "h")
}
