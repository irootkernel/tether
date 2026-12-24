package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/tide"
)

func tempHome(t *testing.T) string {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "tt-cli-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

func TestVersionAndContractZeroAccess(t *testing.T) {
	t.Parallel()

	var out, errBuf bytes.Buffer
	code := cli.RunWithEnv([]string{"version"}, &out, &errBuf, func(string) string { return "" }, func() (string, error) {
		return "", errors.New("home inaccessible")
	})
	if code != 0 || out.String() != "tether v0.1.0\n" || errBuf.Len() != 0 {
		t.Fatalf("version human failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Bare SemVer in version --json and option-position-independent --json version.
	for _, argv := range [][]string{{"version", "--json"}, {"--json", "version"}, {"--version", "--json"}} {
		out.Reset()
		errBuf.Reset()
		code = cli.RunWithEnv(argv, &out, &errBuf, func(string) string { return "" }, func() (string, error) {
			return "", errors.New("home inaccessible")
		})
		if code != 0 || errBuf.Len() != 0 {
			t.Fatalf("%v failed: code=%d err=%q", argv, code, errBuf.String())
		}
		var ident tide.ToolIdentity
		if err := json.Unmarshal(out.Bytes(), &ident); err != nil {
			t.Fatalf("%v invalid json: %v", argv, err)
		}
		if ident.Name != "tether" || ident.Version != "0.1.0" {
			t.Fatalf("%v unexpected payload: %#v", argv, ident)
		}
	}

	// --contract without --json exits 2 with exact stderr notice and empty stdout.
	out.Reset()
	errBuf.Reset()
	code = cli.RunWithEnv([]string{"version", "--contract"}, &out, &errBuf, nil, nil)
	if code != 2 || out.Len() != 0 || errBuf.String() != "tether: --contract requires --json\n" {
		t.Fatalf("version --contract without --json mismatch: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Zero-access version --contract --json with unreadable HOME / TETHER_HOME.
	lockedDir := filepath.Join(tempHome(t), "locked")
	if err := os.MkdirAll(lockedDir, 0o700); err != nil {
		t.Fatalf("mkdir 0700: %v", err)
	}
	if err := os.Chmod(lockedDir, 0o000); err != nil {
		t.Fatalf("chmod 0000: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(lockedDir, 0o700) })

	out.Reset()
	errBuf.Reset()
	code = cli.RunWithEnv(
		[]string{"version", "--contract", "--json"},
		&out,
		&errBuf,
		func(k string) string {
			switch k {
			case "HOME", "ROOT_KERNEL_HOME", "TETHER_HOME":
				return filepath.Join(lockedDir, "sub")
			default:
				return ""
			}
		},
		func() (string, error) { return filepath.Join(lockedDir, "sub"), nil },
	)
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("version --contract --json failed under locked env: code=%d err=%q", code, errBuf.String())
	}
	var contract tide.ContractReport
	if err := json.Unmarshal(out.Bytes(), &contract); err != nil {
		t.Fatalf("unmarshal contract: %v", err)
	}
	if contract.Schema != "tide.contract/v1" || contract.TideVersion != "1.0" {
		t.Fatalf("unexpected contract schema/version: %#v", contract)
	}
	if contract.Surfaces.MCP.Supported || contract.Surfaces.Receipt.Supported {
		t.Fatalf("expected mcp=false and receipt=false: %#v", contract.Surfaces)
	}
	if !contract.Surfaces.Doctor.Supported || contract.Surfaces.Doctor.TargetKind != "none" || contract.Surfaces.Doctor.TargetFlag != nil {
		t.Fatalf("unexpected doctor surface: %#v", contract.Surfaces.Doctor)
	}
	if !contract.Surfaces.Service.Supported || contract.Surfaces.Service.Transport != "uds" {
		t.Fatalf("unexpected service surface: %#v", contract.Surfaces.Service)
	}
	if len(contract.PairedSkills) != 1 || contract.PairedSkills[0].Name != "use-tether" {
		t.Fatalf("unexpected paired_skills: %#v", contract.PairedSkills)
	}

	// Unknown flag with --json emits tide.error/v1 INVALID_USAGE on stdout and empty stderr.
	out.Reset()
	errBuf.Reset()
	code = cli.RunWithEnv([]string{"version", "--json", "--bogus"}, &out, &errBuf, nil, nil)
	if code != 2 || errBuf.Len() != 0 {
		t.Fatalf("expected exit 2 and empty stderr, got code=%d stderr=%q", code, errBuf.String())
	}
	var errRep tide.ErrorReport
	if err := json.Unmarshal(out.Bytes(), &errRep); err != nil || errRep.Error.Code != "INVALID_USAGE" {
		t.Fatalf("expected tide.error/v1 INVALID_USAGE, got %q (err=%v)", out.String(), err)
	}
}

func TestDoctorZeroWriteHumanFormatAndTargetRejection(t *testing.T) {
	t.Parallel()

	home := tempHome(t)
	getenv := func(k string) string {
		if k == "TETHER_HOME" {
			return home
		}
		return ""
	}

	var out, errBuf bytes.Buffer
	// Human `doctor` matches TIDE-CLI header, `[pass] <id>: <summary>` rows, and `  fix: ...` lines.
	code := cli.RunWithEnv([]string{"doctor"}, &out, &errBuf, getenv, nil)
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("doctor human failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if lines[0] != "tether v0.1.0 — ready (service: stopped)" {
		t.Fatalf("unexpected doctor human first line: %q", lines[0])
	}
	for _, row := range lines[1:] {
		if !strings.HasPrefix(row, "[pass] ") {
			t.Fatalf("expected unindented `[pass] <id>: <summary>` row, got %q", row)
		}
	}

	out.Reset()
	errBuf.Reset()
	code = cli.RunWithEnv([]string{"doctor", "--contract", "--json"}, &out, &errBuf, getenv, nil)
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("doctor --contract --json failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	if _, statErr := os.Lstat(home); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("doctor must perform zero writes in empty home; statErr=%v", statErr)
	}

	var rep tide.DoctorReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal doctor report: %v", err)
	}
	if rep.Schema != "tide.doctor/v1" || rep.Status != "ready" || rep.ServiceState != "stopped" {
		t.Fatalf("unexpected doctor report: %#v", rep)
	}
	if rep.Target.Kind != "none" || rep.Target.Root != nil {
		t.Fatalf("unexpected doctor target: %#v", rep.Target)
	}
	for _, chk := range rep.Checks {
		if chk.Status != "pass" {
			t.Fatalf("expected all checks pass on stopped empty home, got %#v", chk)
		}
	}

	// Passing -C or --target fails with INVALID_USAGE (exit 2).
	for _, bad := range [][]string{{"doctor", "-C", "/tmp", "--json"}, {"doctor", "--target=/tmp", "--json"}} {
		out.Reset()
		errBuf.Reset()
		code = cli.RunWithEnv(bad, &out, &errBuf, getenv, nil)
		if code != 2 || errBuf.Len() != 0 {
			t.Fatalf("%v expected exit 2 + empty stderr, got code=%d stderr=%q", bad, code, errBuf.String())
		}
		var errRep tide.ErrorReport
		if err := json.Unmarshal(out.Bytes(), &errRep); err != nil || errRep.Error.Code != "INVALID_USAGE" {
			t.Fatalf("%v expected INVALID_USAGE error json, got %q", bad, out.String())
		}
	}
}

func TestConfigCLIShowInitAndResetWithYesAndDryRun(t *testing.T) {
	t.Parallel()

	home := tempHome(t)
	cfgPath := config.ConfigPath(home)
	getenv := func(k string) string {
		if k == "TETHER_HOME" {
			return home
		}
		return ""
	}

	var out, errBuf bytes.Buffer
	code := cli.RunWithEnv([]string{"config", "show"}, &out, &errBuf, getenv, nil)
	if code != 0 || !strings.Contains(out.String(), cfgPath) || !strings.Contains(out.String(), `listen_addr: "127.0.0.1:47502"`) {
		t.Fatalf("config show failed or omitted config path: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	if _, statErr := os.Lstat(home); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("config show must not write to empty home")
	}

	out.Reset()
	errBuf.Reset()
	code = cli.RunWithEnv([]string{"config", "init", "--json"}, &out, &errBuf, getenv, nil)
	if code != 0 || errBuf.Len() != 0 {
		t.Fatalf("config init --json failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	// Second init returns exit 2 INVALID_USAGE in JSON mode.
	out.Reset()
	errBuf.Reset()
	code = cli.RunWithEnv([]string{"config", "init", "--json"}, &out, &errBuf, getenv, nil)
	if code != 2 || errBuf.Len() != 0 {
		t.Fatalf("duplicate config init --json expected exit 2, got %d (stderr=%q)", code, errBuf.String())
	}

	// Write non-loopback listen_addr directly and ensure config show and doctor fail closed (exit 1).
	badContent := []byte("listen_addr: \"0.0.0.0:47502\"\n")
	if err := os.WriteFile(cfgPath, badContent, 0o600); err != nil {
		t.Fatalf("write bad config: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"config", "show", "--json"}, &out, &errBuf, getenv, nil); code != 1 {
		t.Fatalf("expected config show exit 1 on 0.0.0.0 listen_addr, got %d", code)
	}
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"doctor", "--json"}, &out, &errBuf, getenv, nil); code != 1 {
		t.Fatalf("expected doctor exit 1 on 0.0.0.0 listen_addr, got %d", code)
	}

	// config reset --dry-run exits 0 without modifying config.yaml.
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"config", "reset", "--dry-run"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("config reset --dry-run failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	rawAfterDry, _ := os.ReadFile(cfgPath)
	if !bytes.Equal(rawAfterDry, badContent) {
		t.Fatalf("config reset --dry-run mutated config.yaml: %q", string(rawAfterDry))
	}

	// config reset without --yes refuses (exit 2) without modifying config.yaml.
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"config", "reset"}, &out, &errBuf, getenv, nil); code != 2 {
		t.Fatalf("expected config reset without --yes to exit 2, got %d", code)
	}
	rawAfterRefusal, _ := os.ReadFile(cfgPath)
	if !bytes.Equal(rawAfterRefusal, badContent) {
		t.Fatalf("config reset without --yes mutated config.yaml: %q", string(rawAfterRefusal))
	}

	// config reset --yes repairs config.yaml to valid defaults.
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"config", "reset", "--yes", "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("config reset --yes --json failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"doctor", "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("doctor after config reset --yes failed: code=%d out=%q", code, out.String())
	}
}

func TestCleanAndDaemonStoppedCLI(t *testing.T) {
	t.Parallel()

	home := tempHome(t)
	getenv := func(k string) string {
		if k == "TETHER_HOME" {
			return home
		}
		return ""
	}

	var out, errBuf bytes.Buffer

	// Human daemon status matches TIDE-CLI `"tether daemon: stopped (socket: <path>)"`.
	if code := cli.RunWithEnv([]string{"daemon", "status"}, &out, &errBuf, getenv, nil); code != 0 || errBuf.Len() != 0 {
		t.Fatalf("daemon status human failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	wantStatusLine := "tether daemon: stopped (socket: " + config.SocketPath(home) + ")\n"
	if out.String() != wantStatusLine {
		t.Fatalf("unexpected daemon status human line:\n got: %q\nwant: %q", out.String(), wantStatusLine)
	}

	// Reject -C / --target and conflicting or missing clean scope flags with tide.error/v1 INVALID_USAGE.
	for _, bad := range [][]string{
		{"clean", "-C", "/tmp", "--all", "--json"},
		{"clean", "--target=/tmp", "--all", "--json"},
		{"clean", "--json"},
		{"clean", "--all", "--older-than", "7d", "--json"},
		{"clean", "--older-than", "0d", "--json"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.RunWithEnv(bad, &out, &errBuf, getenv, nil); code != 2 || errBuf.Len() != 0 {
			t.Fatalf("%v expected exit 2 + empty stderr, got code=%d stderr=%q", bad, code, errBuf.String())
		}
		var errRep tide.ErrorReport
		if err := json.Unmarshal(out.Bytes(), &errRep); err != nil || errRep.Error.Code != "INVALID_USAGE" {
			t.Fatalf("%v expected tide.error/v1 INVALID_USAGE, got %q", bad, out.String())
		}
	}

	// daemon status, daemon stop, and clean --dry-run on empty stopped home exit 0 with zero filesystem writes.
	for _, argv := range [][]string{
		{"daemon", "status", "--json"},
		{"daemon", "stop", "--json"},
		{"clean", "--all", "--dry-run", "--json"},
		{"clean", "--older-than", "14d", "--dry-run", "--json"},
		{"--json", "clean", "--older-than=14d", "--dry-run"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.RunWithEnv(argv, &out, &errBuf, getenv, nil); code != 0 || errBuf.Len() != 0 {
			t.Fatalf("%v expected exit 0, got code=%d out=%q stderr=%q", argv, code, out.String(), errBuf.String())
		}
		if _, statErr := os.Lstat(home); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("%v must not create home directory when stopped; statErr=%v", argv, statErr)
		}
	}
}

func TestOAuthStoppedStatusInitAndRevokeCLI(t *testing.T) {
	t.Parallel()

	home := tempHome(t)
	getenv := func(k string) string {
		if k == "TETHER_HOME" {
			return home
		}
		return ""
	}

	var out, errBuf bytes.Buffer
	// oauth status on empty home performs zero filesystem writes.
	if code := cli.RunWithEnv([]string{"oauth", "status", "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("oauth status --json failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	if _, statErr := os.Lstat(home); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("oauth status must perform zero writes on absent home")
	}

	// oauth pair while daemon is stopped returns exit 1 DAEMON_NOT_RUNNING.
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"oauth", "pair", "--json"}, &out, &errBuf, getenv, nil); code != 1 {
		t.Fatalf("expected oauth pair exit 1 when daemon is stopped, got %d (%s)", code, out.String())
	}

	// oauth init-client writes 0600 client.json, and oauth revoke succeeds cleanly.
	out.Reset()
	errBuf.Reset()
	cb := "http" + "://127.0.0.1:44111/cb"
	if code := cli.RunWithEnv([]string{"oauth", "init-client", "--redirect-uri", cb, "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("oauth init-client failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"oauth", "revoke", "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("oauth revoke failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}

func TestRoomCLIUsageAndStoppedZeroWrite(t *testing.T) {
	t.Parallel()

	home := tempHome(t)
	getenv := func(k string) string {
		if k == "TETHER_HOME" {
			return home
		}
		return ""
	}

	var out, errBuf bytes.Buffer
	for _, bad := range [][]string{
		{"room", "--json"},
		{"room", "open", "--json"},
		{"room", "turn", "--room", "r1", "--handle", "h1", "--json"},
		{"room", "wait", "--room", "r1", "--json"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.RunWithEnv(bad, &out, &errBuf, getenv, nil); code != 2 {
			t.Fatalf("%v expected exit 2, got %d (%s)", bad, code, out.String())
		}
	}

	// Stopped daemon returns exit 1 DAEMON_NOT_RUNNING with zero filesystem writes.
	for _, stoppedCmd := range [][]string{
		{"room", "list", "--json"},
		{"room", "read", "--room", "r1", "--json"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := cli.RunWithEnv(stoppedCmd, &out, &errBuf, getenv, nil); code != 1 {
			t.Fatalf("%v expected exit 1 when daemon stopped, got %d", stoppedCmd, code)
		}
		if _, statErr := os.Lstat(home); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("%v must not create home directory when stopped", stoppedCmd)
		}
	}
}
