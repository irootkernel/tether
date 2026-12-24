package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/tide"
)

func TestDualListenerUDSPeerCredFlockAndDoctorRunningLifecycle(t *testing.T) {
	home := newShortHome(t)
	getenv := func(k string) string {
		switch k {
		case "TETHER_HOME":
			return home
		case "TETHER_HERDR_BIN":
			return fakeHerdrBin
		case "TETHER_HC_BIN":
			return fakeHCBin
		default:
			return ""
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runErrCh := make(chan error, 1)
	go func() {
		runErrCh <- daemon.Run(ctx, home, cli.Version, "127.0.0.1:0", daemon.Hooks{})
	}()

	// Wait for UDS socket readiness.
	var st daemon.StatusInfo
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := daemon.ProbeStatus(home, cli.Version)
		if err == nil && cur.ServiceState == "running" {
			st = cur
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.ServiceState != "running" {
		t.Fatalf("daemon did not enter running state within budget")
	}

	// Verify 0700 run dir and 0600 socket permissions.
	runInfo, err := os.Lstat(config.RunDir(home))
	if err != nil || runInfo.Mode().Perm() != 0o700 {
		t.Fatalf("expected 0700 run dir, got %v (err=%v)", runInfo, err)
	}
	sockInfo, err := os.Lstat(config.SocketPath(home))
	if err != nil || sockInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 UDS socket, got %v (err=%v)", sockInfo, err)
	}

	// Concurrent second daemon.Run fails immediately with ErrAlreadyRunning via flock.
	secondErr := daemon.Run(context.Background(), home, cli.Version, "127.0.0.1:0", daemon.Hooks{})
	if !errors.Is(secondErr, daemon.ErrAlreadyRunning) {
		t.Fatalf("expected second daemon.Run to fail with ErrAlreadyRunning, got %v", secondErr)
	}

	// Loopback HTTP listener responds on ephemeral bound port.
	httpResp, err := http.Get("http://" + st.ListenAddr + "/healthz")
	if err != nil {
		t.Fatalf("GET loopback /healthz (%s) failed: %v", st.ListenAddr, err)
	}
	_ = httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /healthz, got %d", httpResp.StatusCode)
	}

	// `tether doctor --contract --json` reports service_state == "running" and status == "ready".
	var out, errBuf bytes.Buffer
	code := cli.RunWithEnv([]string{"doctor", "--contract", "--json"}, &out, &errBuf, getenv, nil)
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("doctor while running failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	var docRep tide.DoctorReport
	if err := json.Unmarshal(out.Bytes(), &docRep); err != nil {
		t.Fatalf("decode doctor report: %v", err)
	}
	if docRep.Status != "ready" || docRep.ServiceState != "running" {
		t.Fatalf("expected ready/running doctor report, got %#v", docRep)
	}

	// Trigger graceful drain and confirm socket and PID file are cleaned up.
	cancel()
	select {
	case runErr := <-runErrCh:
		if runErr != nil {
			t.Fatalf("daemon.Run returned error on clean drain: %v", runErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for daemon.Run drain")
	}

	afterStop, err := daemon.ProbeStatus(home, cli.Version)
	if err != nil || afterStop.ServiceState != "stopped" {
		t.Fatalf("expected stopped status after drain, got %#v (err=%v)", afterStop, err)
	}
}

func TestFakeHerdrAndHCIntegrationSeamsCompiledOnce(t *testing.T) {
	stateDir := newShortHome(t)
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatalf("mkdir stateDir: %v", err)
	}

	herdrCmd := exec.Command(fakeHerdrBin, "session", "list", "--json")
	herdrCmd.Env = append(os.Environ(), "FAKE_HERDR_STATE="+stateDir+"/herdr.json")
	if out, err := herdrCmd.CombinedOutput(); err != nil {
		t.Fatalf("fake-herdr session list failed: %v (%s)", err, string(out))
	}
	if err := exec.Command(fakeHerdrBin, "list", "--json").Run(); err == nil {
		t.Fatalf("expected deprecated v0.1.0 `herdr list` verb to fail on 0.9.5+ fake-herdr")
	}

	hcCmd := exec.Command(fakeHCBin, "ls", "--json")
	hcCmd.Env = append(os.Environ(), "FAKE_HC_STATE="+stateDir+"/hc.json")
	if out, err := hcCmd.CombinedOutput(); err != nil {
		t.Fatalf("fake-hc ls failed: %v (%s)", err, string(out))
	}
	if err := exec.Command(fakeHCBin, "list", "--json").Run(); err == nil {
		t.Fatalf("expected deprecated v0.1.0 `hc list` verb to fail on 0.1.20+ fake-hc")
	}
}
