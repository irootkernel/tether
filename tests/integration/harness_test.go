package integration_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
)

func TestIntegration(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Local-Boundary Integration Suite")
}

var (
	suiteBinDir string
	fakeHCBin   string
	anyFailed   bool
)

var _ = BeforeSuite(func() {
	var err error
	suiteBinDir, err = os.MkdirTemp(config.ShortTempDir(), "tt-intbin-*")
	Expect(err).NotTo(HaveOccurred())

	fakeHCName := "fake-hc"
	if runtime.GOOS == "windows" {
		fakeHCName = "fake-hc.exe"
	}
	fakeHCBin = filepath.Join(suiteBinDir, fakeHCName)

	cmd := exec.Command("go", "build", "-trimpath", "-o", fakeHCBin, "./fakebins/hc")
	out, buildErr := cmd.CombinedOutput()
	Expect(buildErr).NotTo(HaveOccurred(), "build ./fakebins/hc failed:\n%s", string(out))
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
	base, err := os.MkdirTemp(config.ShortTempDir(), "tt-i-*")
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

func startMockCoreSocket(dir string) string {
	GinkgoHelper()
	sockPath := filepath.Join(dir, "hc.sock")
	ln, err := net.Listen("unix", sockPath)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				r := bufio.NewReader(c)
				for {
					line, readErr := r.ReadBytes('\n')
					if readErr != nil {
						return
					}
					var req struct {
						ID     int    `json:"id"`
						Method string `json:"method"`
					}
					if json.Unmarshal(line, &req) != nil {
						return
					}
					var resp string
					switch req.Method {
					case "hello":
						resp = `{"jsonrpc":"2.0","id":1,"result":{"generation":1,"protocol":1}}`
					case "server.status":
						resp = `{"jsonrpc":"2.0","id":2,"result":{"core":{"id":"int-core-1"},"pid":4242,"version":"0.1.23"}}`
					default:
						resp = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"error":{"code":-32601,"message":"unknown"}}`, req.ID)
					}
					if _, writeErr := c.Write([]byte(resp + "\n")); writeErr != nil {
						return
					}
				}
			}(conn)
		}
	}()
	return sockPath
}

func startMockAirlockServer(airlockHome string, locked bool) {
	GinkgoHelper()
	sockPath := filepath.Join(airlockHome, "run", "airlock.sock")
	Expect(os.MkdirAll(filepath.Dir(sockPath), 0o700)).To(Succeed())
	ln, err := net.Listen("unix", sockPath)
	Expect(err).NotTo(HaveOccurred())
	body := fmt.Sprintf(`{"schema":"airlock.envelope/v1","ok":true,"data":{"pane":{"takeover":{"locked":%t}}},"request_id":"req_int0000000000001"}`, locked)
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(body))
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	DeferCleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
}
