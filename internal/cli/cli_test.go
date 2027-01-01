package cli_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/tide"
)

func TestCLI(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal CLI Suite")
}

func tempHome() string {
	base, err := os.MkdirTemp(config.ShortTempDir(), "tt-cli-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

var _ = Describe("TIDE-CLI version, doctor, config, clean, daemon, OAuth, and room surfaces", func() {
	It("serves human, bare-SemVer JSON, and zero-access --contract --json version surfaces", func() {
		var out, errBuf bytes.Buffer
		code := cli.RunWithEnv([]string{"version"}, &out, &errBuf, func(string) string { return "" }, func() (string, error) {
			return "", errors.New("home inaccessible")
		})
		Expect(code).To(Equal(0))
		Expect(out.String()).To(Equal("tether v0.1.1\n"))
		Expect(errBuf.Len()).To(Equal(0))

		for _, argv := range [][]string{{"version", "--json"}, {"--json", "version"}, {"--version", "--json"}} {
			out.Reset()
			errBuf.Reset()
			code = cli.RunWithEnv(argv, &out, &errBuf, func(string) string { return "" }, func() (string, error) {
				return "", errors.New("home inaccessible")
			})
			Expect(code).To(Equal(0))
			Expect(errBuf.Len()).To(Equal(0))
			var ident tide.ToolIdentity
			Expect(json.Unmarshal(out.Bytes(), &ident)).To(Succeed())
			Expect(ident.Name).To(Equal("tether"))
			Expect(ident.Version).To(Equal("0.1.1"))
		}

		out.Reset()
		errBuf.Reset()
		code = cli.RunWithEnv([]string{"version", "--contract"}, &out, &errBuf, nil, nil)
		Expect(code).To(Equal(2))
		Expect(out.Len()).To(Equal(0))
		Expect(errBuf.String()).To(Equal("tether: --contract requires --json\n"))

		lockedDir := filepath.Join(tempHome(), "locked")
		Expect(os.MkdirAll(lockedDir, 0o700)).To(Succeed())
		Expect(os.Chmod(lockedDir, 0o000)).To(Succeed())
		DeferCleanup(func() { _ = os.Chmod(lockedDir, 0o700) })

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
		Expect(code).To(Equal(0))
		Expect(errBuf.Len()).To(Equal(0))
		var contract tide.ContractReport
		Expect(json.Unmarshal(out.Bytes(), &contract)).To(Succeed())
		var rawContract map[string]any
		Expect(json.Unmarshal(out.Bytes(), &rawContract)).To(Succeed())
		Expect(rawContract["surfaces"]).To(HaveLen(7))
		Expect(contract.Schema).To(Equal("tide.contract/v1"))
		Expect(contract.TideVersion).To(Equal("1.0"))
		Expect(contract.Surfaces.MCP.Supported).To(BeFalse())
		Expect(contract.Surfaces.Receipt.Supported).To(BeFalse())
		Expect(contract.Surfaces.Doctor.Supported).To(BeTrue())
		Expect(contract.Surfaces.Doctor.TargetKind).To(Equal("none"))
		Expect(contract.Surfaces.Doctor.TargetFlag).To(BeNil())
		Expect(contract.Surfaces.CLI.ReadOnlyCommands).To(Equal([]string{
			"daemon status",
			"oauth status",
			"room open",
			"room turn",
			"room wait",
			"room read",
			"room list",
			"room close",
		}))
		Expect(contract.Surfaces.CLI.WriteCommands).To(Equal([]string{
			"init",
			"daemon run",
			"daemon start",
			"daemon stop",
			"daemon restart",
			"daemon install",
			"daemon uninstall",
			"oauth init-client",
			"oauth set-password",
			"oauth pair",
			"oauth revoke",
			"clean",
		}))
		Expect(contract.Surfaces.CLI.StateScopes).To(Equal([]string{"tool_home", "uds_daemon"}))
		Expect(contract.Surfaces.CLI.WorktreeRuntimeDirs).NotTo(BeNil())
		Expect(contract.Surfaces.CLI.WorktreeRuntimeDirs).To(BeEmpty())
		Expect(contract.Surfaces.Service.Supported).To(BeTrue())
		Expect(contract.Surfaces.Service.Transport).To(Equal("uds"))
		Expect(contract.PairedSkills).To(HaveLen(1))
		Expect(contract.PairedSkills[0].Name).To(Equal("use-tether"))

		out.Reset()
		errBuf.Reset()
		code = cli.RunWithEnv([]string{"version", "--json", "--bogus"}, &out, &errBuf, nil, nil)
		Expect(code).To(Equal(2))
		Expect(errBuf.Len()).To(Equal(0))
		var errRep tide.ErrorReport
		Expect(json.Unmarshal(out.Bytes(), &errRep)).To(Succeed())
		Expect(errRep.Error.Code).To(Equal("INVALID_USAGE"))
	})

	It("renders zero-write stopped doctor reports and rejects -C/--target", func() {
		home := tempHome()
		missingCoreSock := filepath.Join(filepath.Dir(home), "no-core.sock")
		getenv := func(k string) string {
			switch k {
			case "TETHER_HOME":
				return home
			case "HC_SOCKET":
				return missingCoreSock
			default:
				return ""
			}
		}

		var out, errBuf bytes.Buffer
		code := cli.RunWithEnv([]string{"doctor"}, &out, &errBuf, getenv, nil)
		Expect(code).To(Equal(0))
		Expect(errBuf.Len()).To(Equal(0))
		lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		Expect(lines[0]).To(Equal("tether v0.1.1 — ready (service: stopped)"))
		for _, row := range lines[1:] {
			Expect(row).To(HavePrefix("[pass] "))
		}

		out.Reset()
		errBuf.Reset()
		code = cli.RunWithEnv([]string{"doctor", "--contract", "--json"}, &out, &errBuf, getenv, nil)
		Expect(code).To(Equal(0))
		Expect(errBuf.Len()).To(Equal(0))
		_, statErr := os.Lstat(home)
		Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())

		var rep tide.DoctorReport
		Expect(json.Unmarshal(out.Bytes(), &rep)).To(Succeed())
		Expect(rep.Schema).To(Equal("tide.doctor/v1"))
		Expect(rep.Status).To(Equal("ready"))
		Expect(rep.ServiceState).To(Equal("stopped"))
		Expect(rep.Target.Kind).To(Equal("none"))
		Expect(rep.Target.Root).To(BeNil())
		var foundCoreCheck bool
		for _, chk := range rep.Checks {
			Expect(chk.Status).To(Equal("pass"))
			if chk.ID == "herdr_core.readiness" {
				foundCoreCheck = true
				Expect(chk.Summary).To(ContainSubstring("optional when stopped"))
			}
		}
		Expect(foundCoreCheck).To(BeTrue())

		for _, bad := range [][]string{{"doctor", "-C", "/tmp", "--json"}, {"doctor", "--target=/tmp", "--json"}} {
			out.Reset()
			errBuf.Reset()
			code = cli.RunWithEnv(bad, &out, &errBuf, getenv, nil)
			Expect(code).To(Equal(2))
			Expect(errBuf.Len()).To(Equal(0))
			var errRep tide.ErrorReport
			Expect(json.Unmarshal(out.Bytes(), &errRep)).To(Succeed())
			Expect(errRep.Error.Code).To(Equal("INVALID_USAGE"))
		}
	})

	It("enforces config show, init, and reset --dry-run/--yes guards", func() {
		home := tempHome()
		cfgPath := config.ConfigPath(home)
		missingCoreSock := filepath.Join(filepath.Dir(home), "no-core.sock")
		getenv := func(k string) string {
			switch k {
			case "TETHER_HOME":
				return home
			case "HC_SOCKET":
				return missingCoreSock
			case "TETHER_HERDR_APP_BIN":
				return "none"
			case "AIRLOCK_HOME":
				return filepath.Join(filepath.Dir(home), "airlock")
			default:
				return ""
			}
		}

		var out, errBuf bytes.Buffer
		code := cli.RunWithEnv([]string{"config", "show"}, &out, &errBuf, getenv, nil)
		Expect(code).To(Equal(0))
		Expect(out.String()).To(ContainSubstring(cfgPath))
		Expect(out.String()).To(ContainSubstring(`listen_addr: "127.0.0.1:47502"`))
		_, statErr := os.Lstat(home)
		Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())

		out.Reset()
		errBuf.Reset()
		code = cli.RunWithEnv([]string{"config", "init", "--json"}, &out, &errBuf, getenv, nil)
		Expect(code).To(Equal(0))
		Expect(errBuf.Len()).To(Equal(0))

		out.Reset()
		errBuf.Reset()
		code = cli.RunWithEnv([]string{"config", "init", "--json"}, &out, &errBuf, getenv, nil)
		Expect(code).To(Equal(2))
		Expect(errBuf.Len()).To(Equal(0))

		badContent := []byte("listen_addr: \"0.0.0.0:47502\"\n")
		Expect(config.WriteFileAtomic0600(cfgPath, badContent)).To(Succeed())
		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"config", "show", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(1))
		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"doctor", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(1))

		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"config", "reset", "--dry-run"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		rawAfterDry, _ := os.ReadFile(cfgPath)
		Expect(rawAfterDry).To(Equal(badContent))

		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"config", "reset"}, &out, &errBuf, getenv, nil)).To(Equal(2))
		rawAfterRefusal, _ := os.ReadFile(cfgPath)
		Expect(rawAfterRefusal).To(Equal(badContent))

		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"config", "reset", "--yes", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"doctor", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
	})

	It("validates clean scope flags and keeps stopped daemon/clean dry-run zero-write", func() {
		home := tempHome()
		getenv := func(k string) string {
			if k == "TETHER_HOME" {
				return home
			}
			return ""
		}

		var out, errBuf bytes.Buffer
		Expect(cli.RunWithEnv([]string{"daemon", "status"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		Expect(errBuf.Len()).To(Equal(0))
		Expect(out.String()).To(Equal("tether daemon: stopped (socket: " + config.SocketPath(home) + ")\n"))

		for _, bad := range [][]string{
			{"clean", "-C", "/tmp", "--all", "--json"},
			{"clean", "--target=/tmp", "--all", "--json"},
			{"clean", "--json"},
			{"clean", "--all", "--older-than", "7d", "--json"},
			{"clean", "--older-than", "0d", "--json"},
		} {
			out.Reset()
			errBuf.Reset()
			Expect(cli.RunWithEnv(bad, &out, &errBuf, getenv, nil)).To(Equal(2))
			Expect(errBuf.Len()).To(Equal(0))
			var errRep tide.ErrorReport
			Expect(json.Unmarshal(out.Bytes(), &errRep)).To(Succeed())
			Expect(errRep.Error.Code).To(Equal("INVALID_USAGE"))
		}

		for _, argv := range [][]string{
			{"daemon", "status", "--json"},
			{"daemon", "stop", "--json"},
			{"clean", "--all", "--dry-run", "--json"},
			{"clean", "--older-than", "14d", "--dry-run", "--json"},
			{"--json", "clean", "--older-than=14d", "--dry-run"},
		} {
			out.Reset()
			errBuf.Reset()
			Expect(cli.RunWithEnv(argv, &out, &errBuf, getenv, nil)).To(Equal(0))
			Expect(errBuf.Len()).To(Equal(0))
			_, statErr := os.Lstat(home)
			Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())
		}
	})

	It("handles stopped OAuth status, init-client, pair refusal, and revoke", func() {
		home := tempHome()
		getenv := func(k string) string {
			if k == "TETHER_HOME" {
				return home
			}
			return ""
		}

		var out, errBuf bytes.Buffer
		Expect(cli.RunWithEnv([]string{"oauth", "status", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		_, statErr := os.Lstat(home)
		Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())

		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"oauth", "pair", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(1))

		out.Reset()
		errBuf.Reset()
		cb := "http" + "://127.0.0.1:44111/cb"
		Expect(cli.RunWithEnv([]string{"oauth", "init-client", "--redirect-uri", cb, "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"oauth", "revoke", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
	})

	It("validates room CLI usage and keeps stopped room reads zero-write", func() {
		home := tempHome()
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
			Expect(cli.RunWithEnv(bad, &out, &errBuf, getenv, nil)).To(Equal(2))
		}

		for _, stoppedCmd := range [][]string{
			{"room", "list", "--json"},
			{"room", "read", "--room", "r1", "--json"},
		} {
			out.Reset()
			errBuf.Reset()
			Expect(cli.RunWithEnv(stoppedCmd, &out, &errBuf, getenv, nil)).To(Equal(1))
			_, statErr := os.Lstat(home)
			Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())
		}
	})

	It("prints OS-neutral help text with --no-autostart and OS-aware doctor home remediation", func() {
		var out, errBuf bytes.Buffer
		Expect(cli.RunWithEnv([]string{"--help"}, &out, &errBuf, nil, nil)).To(Equal(0))
		Expect(out.String()).To(ContainSubstring("tether v0.1.1 — Local Remote MCP, Herdr, Aquarium, and Room host bridge"))
		Expect(out.String()).To(ContainSubstring("tether init [--restart] [--no-autostart] [--no-funnel]"))
		Expect(out.String()).NotTo(ContainSubstring("Mac-local"))

		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"help", "init"}, &out, &errBuf, nil, nil)).To(Equal(0))
		Expect(out.String()).To(Equal("Usage: tether init [--restart] [--no-autostart] [--no-funnel]\n"))

		out.Reset()
		errBuf.Reset()
		code := cli.RunWithEnv([]string{"doctor", "--json"}, &out, &errBuf, func(string) string { return "" }, func() (string, error) {
			return "", errors.New("home unavailable")
		})
		Expect(code).To(Equal(1))
		var rep tide.DoctorReport
		Expect(json.Unmarshal(out.Bytes(), &rep)).To(Succeed())
		Expect(rep.Status).To(Equal("blocked"))
		Expect(rep.Remediation).NotTo(BeEmpty())
		if runtime.GOOS == "windows" {
			Expect(rep.Remediation[0]).To(Equal("Configure an absolute TETHER_HOME directory path."))
		} else {
			Expect(rep.Remediation[0]).To(ContainSubstring("<= 103-byte"))
		}
	})

	It("validates daemon run --home and --daemon-log flags and routes startup errors to daemon.log", func() {
		home := tempHome()
		overrideHome := tempHome()
		getenv := func(k string) string {
			if k == "TETHER_HOME" {
				return home
			}
			return ""
		}

		var out, errBuf bytes.Buffer
		for _, bad := range [][]string{
			{"daemon", "status", "--home", overrideHome, "--json"},
			{"daemon", "start", "--home=" + overrideHome, "--json"},
			{"daemon", "stop", "--daemon-log", "--json"},
			{"daemon", "run", "--home", "--json"},
			{"daemon", "run", "--home", "relative/tether-home", "--json"},
			{"daemon", "run", "--home=relative/tether-home", "--json"},
		} {
			out.Reset()
			errBuf.Reset()
			Expect(cli.RunWithEnv(bad, &out, &errBuf, getenv, nil)).To(Equal(2), "args=%v", bad)
			var errRep tide.ErrorReport
			Expect(json.Unmarshal(out.Bytes(), &errRep)).To(Succeed())
			Expect(errRep.Error.Code).To(Equal("INVALID_USAGE"))
		}

		// daemon run --home <abs-dir> --daemon-log overrides TETHER_HOME and routes startup errors to logs/daemon.log.
		prevTetherHome, hadTetherHome := os.LookupEnv("TETHER_HOME")
		DeferCleanup(func() {
			if hadTetherHome {
				_ = os.Setenv("TETHER_HOME", prevTetherHome)
			} else {
				_ = os.Unsetenv("TETHER_HOME")
			}
		})

		out.Reset()
		errBuf.Reset()
		var gotHookHome string
		var gotEnvHome string
		code := cli.RunWithHooks(
			[]string{"daemon", "run", "--home", overrideHome + string(filepath.Separator) + ".", "--daemon-log"},
			&out,
			&errBuf,
			getenv,
			nil,
			func(h string) (daemon.Hooks, error) {
				gotHookHome = h
				gotEnvHome = os.Getenv("TETHER_HOME")
				return daemon.Hooks{}, errors.New("boom hook init failure")
			},
		)
		Expect(code).To(Equal(1))
		Expect(gotHookHome).To(Equal(filepath.Clean(overrideHome)))
		Expect(gotEnvHome).To(Equal(filepath.Clean(overrideHome)))
		Expect(out.Len()).To(Equal(0))
		Expect(errBuf.Len()).To(Equal(0))

		logBytes, err := os.ReadFile(config.DaemonLogPath(overrideHome))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(logBytes)).To(ContainSubstring("boom hook init failure"))
		_, statErr := os.Lstat(home)
		Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())
	})
})
