package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/tide"
)

var _ = Describe("Daemon UDS/loopback listeners, flock exclusivity, and subprocess seams", func() {
	It("binds 0600 UDS and ephemeral loopback HTTP listeners, enforces flock, and drains cleanly", func() {
		home := newShortHome()
		sandbox := filepath.Dir(home)
		getenv := func(k string) string {
			switch k {
			case "TETHER_HOME":
				return home
			case "TETHER_HC_BIN":
				return fakeHCBin
			case "TETHER_HERDR_APP_BIN":
				return "none"
			case "HC_SOCKET":
				return filepath.Join(sandbox, "no-core.sock")
			case "AIRLOCK_HOME":
				return filepath.Join(sandbox, "airlock")
			default:
				return ""
			}
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		readyCh := make(chan daemon.StatusInfo, 1)
		runErrCh := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			runErrCh <- daemon.Run(ctx, home, cli.Version, "127.0.0.1:0", daemon.Hooks{
				OnReady: func(st daemon.StatusInfo) {
					readyCh <- st
				},
			})
		}()

		var st daemon.StatusInfo
		select {
		case st = <-readyCh:
		case err := <-runErrCh:
			Fail("daemon exited before ready: " + err.Error())
		case <-time.After(5 * time.Second):
			Fail("daemon did not enter running state")
		}
		Expect(st.ServiceState).To(Equal("running"))

		if runtime.GOOS != "windows" {
			runInfo, err := os.Lstat(config.RunDir(home))
			Expect(err).NotTo(HaveOccurred())
			Expect(runInfo.Mode().Perm()).To(Equal(os.FileMode(0o700)))
			sockInfo, err := os.Lstat(config.SocketPath(home))
			Expect(err).NotTo(HaveOccurred())
			Expect(sockInfo.Mode().Perm()).To(Equal(os.FileMode(0o600)))
		} else {
			Expect(config.VerifyHomeReadOnly(home)).To(Succeed())
		}

		secondErr := daemon.Run(context.Background(), home, cli.Version, "127.0.0.1:0", daemon.Hooks{})
		Expect(errors.Is(secondErr, daemon.ErrAlreadyRunning)).To(BeTrue())

		httpResp, err := http.Get("http://" + st.ListenAddr + "/healthz")
		Expect(err).NotTo(HaveOccurred())
		_ = httpResp.Body.Close()
		Expect(httpResp.StatusCode).To(Equal(http.StatusOK))

		var out, errBuf bytes.Buffer
		code := cli.RunWithEnv([]string{"doctor", "--contract", "--json"}, &out, &errBuf, getenv, nil)
		Expect(code).To(Equal(0))
		Expect(errBuf.Len()).To(Equal(0))
		var docRep tide.DoctorReport
		Expect(json.Unmarshal(out.Bytes(), &docRep)).To(Succeed())
		Expect(docRep.Status).To(Equal("ready"))
		Expect(docRep.ServiceState).To(Equal("running"))

		cancel()
		select {
		case runErr := <-runErrCh:
			Expect(runErr).NotTo(HaveOccurred())
		case <-time.After(5 * time.Second):
			Fail("timed out waiting for daemon.Run drain")
		}

		afterStop, err := daemon.ProbeStatus(home, cli.Version)
		Expect(err).NotTo(HaveOccurred())
		Expect(afterStop.ServiceState).To(Equal("stopped"))
	})

	It("executes 1x-compiled fake-hc binary and rejects deprecated v0.1.0 flat verbs", func() {
		stateDir := newShortHome()
		Expect(os.MkdirAll(stateDir, 0o700)).To(Succeed())

		hcCmd := exec.Command(fakeHCBin, "ls", "--json")
		hcCmd.Env = append(os.Environ(), "FAKE_HC_STATE="+stateDir+"/hc.json")
		out, err := hcCmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		Expect(exec.Command(fakeHCBin, "list", "--json").Run()).To(HaveOccurred())
	})

	It("auto-suggests free Funnel port 10000 when a TETHER_TAILSCALE_BIN subprocess reports occupied 443 and 8443", func() {
		home := newShortHome()
		sandbox := filepath.Dir(home)
		userHome := filepath.Join(sandbox, "uh")
		ws := filepath.Join(sandbox, "roots", "ws-main")
		Expect(os.MkdirAll(filepath.Join(ws, "repo", ".git"), 0o755)).To(Succeed())
		realWS, _ := filepath.EvalSymlinks(ws)

		var fakeTS string
		httpPrefix := "http" + "://"
		if runtime.GOOS == "windows" {
			fakeTS = filepath.Join(sandbox, "fake-ts.cmd")
			script := "@echo off\r\n" +
				"if \"%1\"==\"status\" (\r\n" +
				"  echo {\"Self\":{\"DNSName\":\"demo.example.\"}}\r\n" +
				"  exit /b 0\r\n" +
				")\r\n" +
				"if \"%1\"==\"funnel\" if \"%2\"==\"status\" (\r\n" +
				"  echo {\"Web\":{\"demo.example:443\":{\"Handlers\":{\"/\":{\"Proxy\":\"" + httpPrefix + "127.0.0.1:7676\"}}},\"demo.example:8443\":{\"Handlers\":{\"/\":{\"Proxy\":\"" + httpPrefix + "127.0.0.1:8766\"}}}},\"AllowFunnel\":{\"demo.example:443\":true}}\r\n" +
				"  exit /b 0\r\n" +
				")\r\n" +
				"exit /b 0\r\n"
			Expect(os.WriteFile(fakeTS, []byte(script), 0o755)).To(Succeed())
		} else {
			fakeTS = filepath.Join(sandbox, "fake-ts.sh")
			script := "#!/bin/sh\n" +
				"if [ \"$1\" = \"status\" ]; then\n" +
				"  echo '{\"Self\":{\"DNSName\":\"demo.example.\"}}'\n" +
				"  exit 0\n" +
				"fi\n" +
				"if [ \"$1\" = \"funnel\" ] && [ \"$2\" = \"status\" ]; then\n" +
				"  echo '{\"Web\":{\"demo.example:443\":{\"Handlers\":{\"/\":{\"Proxy\":\"" + httpPrefix + "127.0.0.1:7676\"}}},\"demo.example:8443\":{\"Handlers\":{\"/\":{\"Proxy\":\"" + httpPrefix + "127.0.0.1:8766\"}}}},\"AllowFunnel\":{\"demo.example:443\":true}}'\n" +
				"  exit 0\n" +
				"fi\n" +
				"exit 0\n"
			Expect(os.WriteFile(fakeTS, []byte(script), 0o755)).To(Succeed())
		}

		inputs := strings.Join([]string{
			realWS,
			"",
			"",
			"",
			"-",
			"Str0ng!Pass#26",
			"Str0ng!Pass#26",
			"y",
			"n",
		}, "\r") + "\r"

		var out, errBuf bytes.Buffer
		code := cli.RunWithIO(
			[]string{"init", "--no-launchd", "--no-funnel"},
			strings.NewReader(inputs),
			&out,
			&errBuf,
			func(k string) string {
				switch k {
				case "TETHER_HOME":
					return home
				case "TETHER_INIT_RAW_MODE":
					return "1"
				case "TETHER_TAILSCALE_BIN":
					return fakeTS
				default:
					return ""
				}
			},
			func() (string, error) { return userHome, nil },
			nil,
		)
		Expect(code).To(Equal(0), "stdout=%s stderr=%s", out.String(), errBuf.String())
		rendered := out.String()
		Expect(rendered).To(ContainSubstring("active Funnel :443"))
		Expect(rendered).To(ContainSubstring("active Tailscale Serve :8443"))
		Expect(rendered).To(ContainSubstring("[10000]:"))

		saved, _, err := config.Show(home)
		Expect(err).NotTo(HaveOccurred())
		Expect(saved.FunnelPort).To(Equal(10000))
	})
})
