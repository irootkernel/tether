package integration_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

var (
	suiteBinDir  string
	fakeHerdrBin string
	fakeHCBin    string
)

func TestMain(m *testing.M) {
	var err error
	suiteBinDir, err = os.MkdirTemp("/tmp", "tt-intbin-*")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "create integration bin dir: %v\n", err)
		os.Exit(1)
	}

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
		if buildErr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "build %s failed: %v\n%s\n", target.pkg, buildErr, string(out))
			_ = os.RemoveAll(suiteBinDir)
			os.Exit(1)
		}
	}

	code := m.Run()
	_ = os.RemoveAll(suiteBinDir)
	os.Exit(code)
}

func newShortHome(t *testing.T) string {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "tt-i-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "h")
}
