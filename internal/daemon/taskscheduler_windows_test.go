//go:build windows

package daemon_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/daemon"
)

func encodeUTF16LEWithBOM(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(u16)*2)
	out[0] = 0xFF
	out[1] = 0xFE
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(out[2+2*i:2+2*i+2], v)
	}
	return out
}

func decodeUTF16LEWithBOM(raw []byte) string {
	GinkgoHelper()
	Expect(len(raw)).To(BeNumerically(">=", 2))
	Expect(raw[0]).To(Equal(byte(0xFF)))
	Expect(raw[1]).To(Equal(byte(0xFE)))
	Expect((len(raw) - 2) % 2).To(Equal(0))
	u16 := make([]uint16, (len(raw)-2)/2)
	for i := range u16 {
		u16[i] = binary.LittleEndian.Uint16(raw[2+2*i : 2+2*i+2])
	}
	return string(utf16.Decode(u16))
}

func encodeUTF16LEBOMLess(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	out := make([]byte, len(u16)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(out[2*i:2*i+2], v)
	}
	return out
}

var _ = Describe("Windows Task Scheduler auto-start XML and lifecycle", func() {
	It("renders conhost --headless XML-escaped Task Scheduler 1.2 XML with --home, --daemon-log, spaces, and apostrophes", func() {
		exePath := `C:\Program Files\Root & Kernel\tether.exe`
		homePath := `C:\Users\O'Connor\My Tether<1>`
		userHome := `C:\Users\O'Connor`

		xmlBytes := daemon.BuildTaskSchedulerXML(exePath, homePath, userHome, `CORP\alice`)
		Expect(bytes.HasPrefix(xmlBytes, []byte{0xFF, 0xFE})).To(BeTrue())
		xmlStr := decodeUTF16LEWithBOM(xmlBytes)

		Expect(xmlStr).To(HavePrefix(`<?xml version="1.0" encoding="UTF-16"?>`))
		Expect(xmlStr).To(ContainSubstring(`<LogonTrigger>`))
		Expect(xmlStr).To(ContainSubstring(`<Enabled>true</Enabled>`))
		Expect(xmlStr).To(ContainSubstring(`<UserId>CORP\alice</UserId>`))
		Expect(xmlStr).To(ContainSubstring(`<Principal id="Author">`))
		Expect(xmlStr).To(ContainSubstring(`<LogonType>InteractiveToken</LogonType>`))
		Expect(xmlStr).To(ContainSubstring(`<RunLevel>LeastPrivilege</RunLevel>`))
		Expect(xmlStr).To(ContainSubstring(`<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>`))
		Expect(xmlStr).To(ContainSubstring(`<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>`))
		Expect(xmlStr).To(ContainSubstring(`<StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>`))
		Expect(xmlStr).To(ContainSubstring(`<AllowHardTerminate>true</AllowHardTerminate>`))
		Expect(xmlStr).To(ContainSubstring(`<StartWhenAvailable>true</StartWhenAvailable>`))
		Expect(xmlStr).To(ContainSubstring(`<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>`))
		Expect(xmlStr).To(ContainSubstring(`<RestartOnFailure>`))
		Expect(xmlStr).To(ContainSubstring(`<Interval>PT1M</Interval>`))
		Expect(xmlStr).To(ContainSubstring(`<Count>3</Count>`))
		Expect(xmlStr).To(ContainSubstring(`<Hidden>true</Hidden>`))
		homeSum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(homePath))))
		homeHash := hex.EncodeToString(homeSum[:8])
		Expect(xmlStr).To(ContainSubstring(`<Description>Tether Remote MCP Daemon (home: C:\Users\O&apos;Connor\My Tether&lt;1&gt;, home_sha256: ` + homeHash + `)</Description>`))
		Expect(strings.ToLower(xmlStr)).To(ContainSubstring(`\system32\conhost.exe</command>`))
		Expect(xmlStr).To(ContainSubstring(`<Arguments>--headless &quot;C:\Program Files\Root &amp; Kernel\tether.exe&quot; daemon run --home &quot;C:\Users\O&apos;Connor\My Tether&lt;1&gt;&quot; --daemon-log</Arguments>`))
		Expect(xmlStr).To(ContainSubstring(`<WorkingDirectory>C:\Users\O&apos;Connor\My Tether&lt;1&gt;</WorkingDirectory>`))

		noUserBytes := daemon.BuildTaskSchedulerXML(exePath, homePath, userHome, "")
		Expect(bytes.HasPrefix(noUserBytes, []byte{0xFF, 0xFE})).To(BeTrue())
		noUserXML := decodeUTF16LEWithBOM(noUserBytes)
		Expect(noUserXML).NotTo(ContainSubstring(`<UserId>`))
	})

	It("installs and uninstalls Task Scheduler auto-start using injected fake CommandRunner without subprocesses", func() {
		home := tempDaemonHome()
		userHome := GinkgoT().TempDir()
		exePath := filepath.Join(userHome, "tether.exe")

		// Start an in-process daemon so InstallAutoStart sees ServiceState=="running" without spawning a subprocess.
		runCtx, cancelRun := context.WithCancel(context.Background())
		readyCh := make(chan daemon.StatusInfo, 1)
		runDone := make(chan error, 1)
		go func() {
			runDone <- daemon.Run(runCtx, home, "0.1.1", "127.0.0.1:0", daemon.Hooks{
				OnReady: func(st daemon.StatusInfo) {
					readyCh <- st
				},
			})
		}()
		DeferCleanup(func() {
			cancelRun()
			Eventually(runDone, 5*time.Second).Should(Receive())
		})
		var liveStatus daemon.StatusInfo
		Eventually(readyCh, 5*time.Second).Should(Receive(&liveStatus))

		type schCall struct {
			bin  string
			args []string
		}
		var calls []schCall
		var capturedXMLPath string
		var capturedXMLBody []byte

		getenv := func(k string) string {
			if k == "TETHER_SCHTASKS_BIN" {
				return `C:\fake\schtasks.exe`
			}
			return ""
		}
		uhFn := func() (string, error) { return userHome, nil }

		installRunner := func(_ context.Context, bin string, args []string, _ []string) ([]byte, []byte, error) {
			calls = append(calls, schCall{bin: bin, args: append([]string{}, args...)})
			if len(args) >= 5 && args[0] == "/Create" && args[3] == "/XML" {
				capturedXMLPath = args[4]
				raw, err := os.ReadFile(capturedXMLPath)
				Expect(err).NotTo(HaveOccurred())
				capturedXMLBody = raw
				return []byte("SUCCESS"), nil, nil
			}
			return nil, []byte("unexpected args"), errors.New("unexpected")
		}

		res, err := daemon.InstallAutoStart(context.Background(), home, "0.1.1", exePath, getenv, uhFn, installRunner)
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Label).To(Equal(daemon.TaskSchedulerName))
		Expect(res.Path).To(Equal(daemon.TaskSchedulerName))
		Expect(res.ErrorCode).To(Equal("TASKSCHEDULER_INSTALL_FAILED"))
		Expect(res.Status.ServiceState).To(Equal("running"))
		Expect(res.Status.PID).To(Equal(liveStatus.PID))
		Expect(calls).To(HaveLen(1))
		Expect(calls[0].bin).To(Equal(`C:\fake\schtasks.exe`))
		Expect(calls[0].args[:4]).To(Equal([]string{"/Create", "/TN", daemon.TaskSchedulerName, "/XML"}))
		Expect(calls[0].args[5]).To(Equal("/F"))
		Expect(bytes.HasPrefix(capturedXMLBody, []byte{0xFF, 0xFE})).To(BeTrue())
		capturedXMLStr := decodeUTF16LEWithBOM(capturedXMLBody)
		Expect(capturedXMLStr).To(HavePrefix(`<?xml version="1.0" encoding="UTF-16"?>`))
		Expect(capturedXMLStr).To(ContainSubstring(filepath.Clean(home)))

		// Temporary XML file in run/ must be cleaned up on return.
		_, statErr := os.Lstat(capturedXMLPath)
		Expect(errors.Is(statErr, os.ErrNotExist)).To(BeTrue())

		Expect(daemon.AutoStartInstallFields(res)).To(Equal(map[string]any{"task_name": daemon.TaskSchedulerName}))
		Expect(daemon.AutoStartPromptText()).To(Equal(`Install Windows Task Scheduler logon auto-start task (\RootKernel\Tether)? [Y/n]: `))
		Expect(daemon.AutoStartInstalledMessage(res)).To(ContainSubstring(daemon.TaskSchedulerName))
		Expect(daemon.AutoStartInstallWarning(errors.New("denied"))).To(ContainSubstring("denied"))

		// Uninstall for an unrelated home (prefix collision check) must NOT invoke /Delete.
		calls = nil
		otherHomeXML := daemon.BuildTaskSchedulerXML(exePath, home+"-other", userHome, "")
		noMatchRunner := func(_ context.Context, bin string, args []string, _ []string) ([]byte, []byte, error) {
			calls = append(calls, schCall{bin: bin, args: append([]string{}, args...)})
			if len(args) > 0 && args[0] == "/Query" {
				return otherHomeXML, nil, nil
			}
			return nil, []byte("should not delete unrelated home"), errors.New("unexpected delete")
		}
		unResOther, err := daemon.UninstallAutoStart(context.Background(), home, "0.1.1", getenv, uhFn, noMatchRunner)
		Expect(err).NotTo(HaveOccurred())
		Expect(unResOther.Removed).To(BeFalse())
		Expect(unResOther.ErrorCode).To(Equal("TASKSCHEDULER_UNINSTALL_FAILED"))
		Expect(daemon.AutoStartUninstalledMessage(unResOther)).To(Equal("no matching Task Scheduler task " + daemon.TaskSchedulerName + " removed for this home\n"))
		Expect(calls).To(HaveLen(1))
		Expect(calls[0].args).To(Equal([]string{"/Query", "/TN", daemon.TaskSchedulerName, "/XML"}))

		// Uninstall matching home (even when schtasks /Query returns UTF-16 LE BOM XML with encoding="UTF-16" and uppercased home path) deletes task cleanly.
		calls = nil
		utf16Text := strings.ReplaceAll(capturedXMLStr, filepath.Clean(home), strings.ToUpper(filepath.Clean(home)))
		utf16XML := encodeUTF16LEWithBOM(utf16Text)
		matchRunner := func(_ context.Context, bin string, args []string, _ []string) ([]byte, []byte, error) {
			calls = append(calls, schCall{bin: bin, args: append([]string{}, args...)})
			if len(args) > 0 && args[0] == "/Query" {
				return utf16XML, nil, nil
			}
			if len(args) > 0 && args[0] == "/Delete" {
				return []byte("SUCCESS"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		}
		unRes, err := daemon.UninstallAutoStart(context.Background(), home, "0.1.1", getenv, uhFn, matchRunner)
		Expect(err).NotTo(HaveOccurred())
		Expect(unRes.Removed).To(BeTrue())
		Expect(daemon.AutoStartUninstallFields(unRes)).To(Equal(map[string]any{
			"task_removed": true,
			"task_name":    daemon.TaskSchedulerName,
		}))
		Expect(daemon.AutoStartUninstalledMessage(unRes)).To(ContainSubstring(daemon.TaskSchedulerName))
		Expect(calls).To(HaveLen(2))
		Expect(calls[1].args).To(Equal([]string{"/Delete", "/TN", daemon.TaskSchedulerName, "/F"}))
	})

	It("matches apostrophe and non-ASCII UTF-16LE paths via XML decoding and fails closed on query or parse errors", func() {
		getenv := func(k string) string {
			if k == "TETHER_SCHTASKS_BIN" {
				return `C:\fake\schtasks.exe`
			}
			return ""
		}
		uhFn := func() (string, error) { return GinkgoT().TempDir(), nil }

		// 1. Apostrophe path with literal ' (not &apos;) in UTF-8 Task Scheduler XML matches cleanly.
		aposHome := `C:\Users\O'Connor\.root-kernel\tether`
		aposXMLStr := strings.Replace(decodeUTF16LEWithBOM(daemon.BuildTaskSchedulerXML(`C:\Program Files\Tether\tether.exe`, aposHome, `C:\Users\O'Connor`, "")), `encoding="UTF-16"`, `encoding="UTF-8"`, 1)
		aposXML := strings.ReplaceAll(aposXMLStr, "&apos;", "'")
		var deletedApos bool
		aposRunner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return []byte(aposXML), nil, nil
			}
			if len(args) > 0 && args[0] == "/Delete" {
				deletedApos = true
				return []byte("SUCCESS"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		}
		resApos, err := daemon.UninstallAutoStart(context.Background(), aposHome, "0.1.1", getenv, uhFn, aposRunner)
		Expect(err).NotTo(HaveOccurred())
		Expect(resApos.Removed).To(BeTrue())
		Expect(deletedApos).To(BeTrue())

		// 2. Non-ASCII Korean UTF-16LE (both BOM and BOM-less) matches cleanly.
		krHome := `C:\Users\홍길동\.root-kernel\tether`
		krXMLStr := decodeUTF16LEWithBOM(daemon.BuildTaskSchedulerXML(`C:\Users\홍길동\bin\tether.exe`, krHome, `C:\Users\홍길동`, ""))
		for _, encoded := range [][]byte{encodeUTF16LEWithBOM(krXMLStr), encodeUTF16LEBOMLess(krXMLStr)} {
			deleted := false
			krRunner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
				if len(args) > 0 && args[0] == "/Query" {
					return encoded, nil, nil
				}
				if len(args) > 0 && args[0] == "/Delete" {
					deleted = true
					return []byte("SUCCESS"), nil, nil
				}
				return nil, nil, errors.New("unexpected")
			}
			resKR, krErr := daemon.UninstallAutoStart(context.Background(), krHome, "0.1.1", getenv, uhFn, krRunner)
			Expect(krErr).NotTo(HaveOccurred())
			Expect(resKR.Removed).To(BeTrue())
			Expect(deleted).To(BeTrue())
		}

		// 3. Language-independent task absence verification via /Query /FO CSV /NH:
		//    - Raw CP949 stderr bytes on /Query /TN ... /XML exit 1 + CSV listing other tasks (with CP949 localized columns, no \RootKernel\Tether).
		//    - Empty CSV output (0 rows) on exit 1.
		cp949Stderr := []byte{0xBF, 0xC0, 0xB7, 0xF9, ':', ' ', 0xC1, 0xF6, 0xC1, 0xA4}
		cp949OtherTasksCSV := append([]byte(`"\Microsoft\Windows\Defrag\ScheduledDefrag","N/A","`), 0xC1, 0xD8, 0xBA, 0xF1)
		cp949OtherTasksCSV = append(cp949OtherTasksCSV, []byte("\"\r\n\"\\Other\\Task\",\"2027-01-01\",\"Ready\"\r\n")...)
		lazyQuotesOtherCSV := []byte("\"\\Other\\Task\",\"status \"quoted\" value\"\r\n\"\\Second\\Task\",\"N/A\",\"Ready\",\"extra\"\r\n")
		for _, tc := range []struct {
			name   string
			stderr []byte
			csvOut []byte
		}{
			{name: "CP949 stderr with other tasks in CSV", stderr: cp949Stderr, csvOut: cp949OtherTasksCSV},
			{name: "empty CSV output (0 rows)", stderr: []byte("ERROR: The system cannot find the file specified."), csvOut: nil},
			{name: "CSV with lazy quotes and variable column counts", stderr: cp949Stderr, csvOut: lazyQuotesOtherCSV},
		} {
			var csvQueried bool
			absentRunner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
				if len(args) >= 4 && args[0] == "/Query" && args[1] == "/TN" {
					return nil, tc.stderr, errors.New("exit status 1")
				}
				if len(args) >= 4 && args[0] == "/Query" && args[1] == "/FO" && args[2] == "CSV" && args[3] == "/NH" {
					csvQueried = true
					return tc.csvOut, nil, nil
				}
				return nil, nil, errors.New("should not delete absent task")
			}
			resAbsent, absentErr := daemon.UninstallAutoStart(context.Background(), aposHome, "0.1.1", getenv, uhFn, absentRunner)
			Expect(absentErr).NotTo(HaveOccurred(), "case=%s", tc.name)
			Expect(resAbsent.Removed).To(BeFalse(), "case=%s", tc.name)
			Expect(csvQueried).To(BeTrue(), "case=%s", tc.name)
		}

		// 4. Fail-closed cases: task present in CSV, CSV query error, malformed CSV, wrapped timeout, canceled ctx,
		//    unrecognized exit codes, missing binary, access denied, and garbled XML.
		canceledCtx, cancelFn := context.WithCancel(context.Background())
		cancelFn()

		failClosedCases := []struct {
			name          string
			ctx           context.Context
			stdout        []byte
			stderr        []byte
			err           error
			csvOut        []byte
			csvErr        error
			forbidCSVCall bool
		}{
			{name: "timeout", err: context.DeadlineExceeded, forbidCSVCall: true},
			{name: "wrapped DefaultCommandRunner timeout", stderr: []byte("ERROR: The system cannot find the file specified."), err: fmt.Errorf("%w (exit status 1)", context.DeadlineExceeded), forbidCSVCall: true},
			{name: "canceled context on exit 1", ctx: canceledCtx, stderr: []byte("ERROR: The system cannot find the file specified."), err: errors.New("exit status 1"), forbidCSVCall: true},
			{name: "context.Canceled error", err: context.Canceled, forbidCSVCall: true},
			{name: "missing binary", err: exec.ErrNotFound, forbidCSVCall: true},
			{name: "exit status 2", stderr: []byte("ERROR: The system cannot find the file specified."), err: errors.New("exit status 2"), forbidCSVCall: true},
			{name: "exit status 5", stderr: []byte("ERROR: The system cannot find the file specified."), err: errors.New("exit status 5"), forbidCSVCall: true},
			{
				name:   "exit 1 but task listed in CSV (case-insensitive)",
				stderr: cp949Stderr,
				err:    errors.New("exit status 1"),
				csvOut: []byte("\"\\Other\\Task\",\"N/A\",\"Ready\"\r\n\"\\rootkernel\\tether\",\"N/A\",\"Ready\"\r\n"),
			},
			{
				name:   "exit 1 and CSV query fails (access denied)",
				stderr: []byte("ERROR: Access is denied."),
				err:    errors.New("exit status 1"),
				csvErr: errors.New("exit status 1"),
			},
			{
				name:   "access denied on exit 1 while task present in CSV",
				stderr: []byte("오류: 액세스가 거부되었습니다."),
				err:    errors.New("exit status 1"),
				csvOut: []byte("\"\\RootKernel\\Tether\",\"N/A\",\"Ready\"\r\n"),
			},
			{
				name:   "exit 1 and task listed in UTF-16LE BOM CSV with lazy quotes",
				stderr: cp949Stderr,
				err:    errors.New("exit status 1"),
				csvOut: encodeUTF16LEWithBOM("\"\\Other\\Task\",\"lazy \"quote\" col\"\r\n\"\\RootKernel\\Tether\",\"N/A\",\"Ready\"\r\n"),
			},
			{name: "garbled XML", stdout: []byte("<Task><RegistrationInfo><Description>broken")},
			{name: "garbled non-XML CP949 bytes", stdout: []byte{0xC8, 0xAB, 0xB1, 0xE6, '<', 'T', 'a', 's', 'k', '>'}},
		}
		for _, tc := range failClosedCases {
			callCtx := tc.ctx
			if callCtx == nil {
				callCtx = context.Background()
			}
			var csvCalled bool
			var deleteCalled bool
			fcRunner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
				if len(args) >= 4 && args[0] == "/Query" && args[1] == "/TN" {
					return tc.stdout, tc.stderr, tc.err
				}
				if len(args) >= 4 && args[0] == "/Query" && args[1] == "/FO" && args[2] == "CSV" && args[3] == "/NH" {
					csvCalled = true
					return tc.csvOut, nil, tc.csvErr
				}
				if len(args) > 0 && args[0] == "/Delete" {
					deleteCalled = true
				}
				return nil, nil, errors.New("should not delete on query error")
			}
			fcRes, fcErr := daemon.UninstallAutoStart(callCtx, aposHome, "0.1.1", getenv, uhFn, fcRunner)
			Expect(fcErr).To(HaveOccurred(), "expected fail-closed error for %s", tc.name)
			Expect(fcRes.Removed).To(BeFalse(), "expected Removed=false for %s", tc.name)
			Expect(deleteCalled).To(BeFalse(), "expected no /Delete call for %s", tc.name)
			if tc.forbidCSVCall {
				Expect(csvCalled).To(BeFalse(), "expected no CSV fallback call for %s", tc.name)
			}
		}
	})

	It("handles Unicode case-folding length expansion (İ and ẞ) and rejects malformed home_sha256 markers", func() {
		getenv := func(k string) string {
			if k == "TETHER_SCHTASKS_BIN" {
				return `C:\fake\schtasks.exe`
			}
			return ""
		}
		uhFn := func() (string, error) { return GinkgoT().TempDir(), nil }

		// 1. Turkish dotted capital I (İ -> i + U+0307 expands UTF-8 byte length):
		//    tether2 XML must not match tether home, and must match tether2 home.
		ibrahimHome := `C:\Users\İbrahim\.root-kernel\tether`
		ibrahimHome2 := `C:\Users\İbrahim\.root-kernel\tether2`
		ibrahimXML2 := daemon.BuildTaskSchedulerXML(`C:\Users\İbrahim\bin\tether.exe`, ibrahimHome2, `C:\Users\İbrahim`, "")

		resMismatch, err := daemon.UninstallAutoStart(context.Background(), ibrahimHome, "0.1.1", getenv, uhFn, func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return ibrahimXML2, nil, nil
			}
			return nil, nil, errors.New("should not delete sibling tether2 home")
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resMismatch.Removed).To(BeFalse())

		deletedIbrahim2 := false
		resMatch, err := daemon.UninstallAutoStart(context.Background(), ibrahimHome2, "0.1.1", getenv, uhFn, func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return ibrahimXML2, nil, nil
			}
			if len(args) > 0 && args[0] == "/Delete" {
				deletedIbrahim2 = true
				return []byte("SUCCESS"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resMatch.Removed).To(BeTrue())
		Expect(deletedIbrahim2).To(BeTrue())

		// 2. German capital sharp S (ẞ -> ß shrinks UTF-8 byte length):
		//    matches own home and does not match sibling tether2.
		groszHome := `C:\Users\GROẞ\.root-kernel\tether`
		groszHome2 := `C:\Users\GROẞ\.root-kernel\tether2`
		groszXML := daemon.BuildTaskSchedulerXML(`C:\Users\GROẞ\bin\tether.exe`, groszHome, `C:\Users\GROẞ`, "")

		deletedGrosz := false
		resGroszOwn, err := daemon.UninstallAutoStart(context.Background(), groszHome, "0.1.1", getenv, uhFn, func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return groszXML, nil, nil
			}
			if len(args) > 0 && args[0] == "/Delete" {
				deletedGrosz = true
				return []byte("SUCCESS"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resGroszOwn.Removed).To(BeTrue())
		Expect(deletedGrosz).To(BeTrue())

		resGroszSibling, err := daemon.UninstallAutoStart(context.Background(), groszHome2, "0.1.1", getenv, uhFn, func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return groszXML, nil, nil
			}
			return nil, nil, errors.New("should not delete sibling GROẞ home")
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resGroszSibling.Removed).To(BeFalse())

		// 3. Legacy (no home_sha256) XML containing İbrahim exercises hasASCIIPrefixFold cleanly without ToLower byte-offset slicing.
		legacyIbrahimXML := []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>TETHER REMOTE MCP DAEMON (home: %s)</Description>
  </RegistrationInfo>
  <Actions Context="Author">
    <Exec>
      <Command>C:\Windows\System32\conhost.exe</Command>
      <Arguments>--headless C:\bin\tether.exe daemon run</Arguments>
    </Exec>
  </Actions>
</Task>`, ibrahimHome))

		deletedLegacyIbrahim := false
		resLegacyMatch, err := daemon.UninstallAutoStart(context.Background(), ibrahimHome, "0.1.1", getenv, uhFn, func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return legacyIbrahimXML, nil, nil
			}
			if len(args) > 0 && args[0] == "/Delete" {
				deletedLegacyIbrahim = true
				return []byte("SUCCESS"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resLegacyMatch.Removed).To(BeTrue())
		Expect(deletedLegacyIbrahim).To(BeTrue())

		resLegacyOther, err := daemon.UninstallAutoStart(context.Background(), ibrahimHome2, "0.1.1", getenv, uhFn, func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return legacyIbrahimXML, nil, nil
			}
			return nil, nil, errors.New("should not delete sibling legacy home")
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(resLegacyOther.Removed).To(BeFalse())

		// 4. Malformed (non-hex) and truncated (8-char) home_sha256 markers fail closed even when WorkingDirectory/Arguments match.
		ibrahimSum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(ibrahimHome2))))
		ibrahimHash := hex.EncodeToString(ibrahimSum[:8])
		ibrahimXML2Str := decodeUTF16LEWithBOM(ibrahimXML2)
		for _, tc := range []struct {
			name    string
			badHash string
		}{
			{name: "malformed home_sha256: xyz", badHash: "xyz"},
			{name: "truncated 8-char home_sha256: 01234567", badHash: "01234567"},
		} {
			badXMLStr := strings.ReplaceAll(ibrahimXML2Str, "home_sha256: "+ibrahimHash, "home_sha256: "+tc.badHash)
			Expect(badXMLStr).NotTo(Equal(ibrahimXML2Str))
			badXML := encodeUTF16LEWithBOM(badXMLStr)
			var deleteCalled bool
			badRes, badErr := daemon.UninstallAutoStart(context.Background(), ibrahimHome2, "0.1.1", getenv, uhFn, func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
				if len(args) > 0 && args[0] == "/Query" {
					return badXML, nil, nil
				}
				if len(args) > 0 && args[0] == "/Delete" {
					deleteCalled = true
				}
				return nil, nil, errors.New("should not delete on malformed home_sha256")
			})
			Expect(badErr).To(HaveOccurred(), "expected fail-closed error for %s", tc.name)
			Expect(badRes.Removed).To(BeFalse(), "expected Removed=false for %s", tc.name)
			Expect(deleteCalled).To(BeFalse(), "expected no /Delete call for %s", tc.name)
		}
	})

	It("matches home_sha256 across CP949 invalid-UTF-8 and ?-substituted XML while failing closed on legacy non-UTF-8 or garbled XML", func() {
		getenv := func(k string) string {
			if k == "TETHER_SCHTASKS_BIN" {
				return `C:\fake\schtasks.exe`
			}
			return ""
		}
		uhFn := func() (string, error) { return GinkgoT().TempDir(), nil }

		krHome := `C:\Users\홍길동\.root-kernel\tether`
		otherHome := `C:\Users\김철수\.root-kernel\tether`
		baseUTF8XML := []byte(strings.Replace(decodeUTF16LEWithBOM(daemon.BuildTaskSchedulerXML(`C:\Users\홍길동\bin\tether.exe`, krHome, `C:\Users\홍길동`, "")), `encoding="UTF-16"`, `encoding="UTF-8"`, 1))

		// 1. CP949 raw invalid-UTF-8 bytes (0xC8 0xAB 0xB1 0xE6 0xB5 0xBF for 홍길동) in <Description>/<WorkingDirectory> alongside ASCII home_sha256.
		cp949Name := []byte{0xC8, 0xAB, 0xB1, 0xE6, 0xB5, 0xBF}
		cp949XML := bytes.ReplaceAll(baseUTF8XML, []byte("홍길동"), cp949Name)
		Expect(cp949XML).NotTo(Equal(baseUTF8XML))

		deletedOwn := false
		ownCP949Runner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return cp949XML, nil, nil
			}
			if len(args) > 0 && args[0] == "/Delete" {
				deletedOwn = true
				return []byte("SUCCESS"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		}
		resOwn, err := daemon.UninstallAutoStart(context.Background(), krHome, "0.1.1", getenv, uhFn, ownCP949Runner)
		Expect(err).NotTo(HaveOccurred())
		Expect(resOwn.Removed).To(BeTrue())
		Expect(deletedOwn).To(BeTrue())

		otherCP949Runner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return cp949XML, nil, nil
			}
			return nil, nil, errors.New("should not delete other home")
		}
		resOther, err := daemon.UninstallAutoStart(context.Background(), otherHome, "0.1.1", getenv, uhFn, otherCP949Runner)
		Expect(err).NotTo(HaveOccurred())
		Expect(resOther.Removed).To(BeFalse())

		// 2. ?-substituted non-ASCII path with matching home_sha256 matches own home cleanly.
		qXML := bytes.ReplaceAll(baseUTF8XML, []byte("홍길동"), []byte("???"))
		Expect(qXML).NotTo(Equal(baseUTF8XML))
		deletedQ := false
		qRunner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return qXML, nil, nil
			}
			if len(args) > 0 && args[0] == "/Delete" {
				deletedQ = true
				return []byte("SUCCESS"), nil, nil
			}
			return nil, nil, errors.New("unexpected")
		}
		resQ, err := daemon.UninstallAutoStart(context.Background(), krHome, "0.1.1", getenv, uhFn, qRunner)
		Expect(err).NotTo(HaveOccurred())
		Expect(resQ.Removed).To(BeTrue())
		Expect(deletedQ).To(BeTrue())

		// 3. Legacy CP949 invalid-UTF-8 XML without home_sha256 marker fails closed.
		krSum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(krHome))))
		krHash := hex.EncodeToString(krSum[:8])
		legacyCP949XML := bytes.ReplaceAll(cp949XML, []byte(", home_sha256: "+krHash), nil)
		Expect(legacyCP949XML).NotTo(Equal(cp949XML))
		var legacyDeleteCalled bool
		legacyRunner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			if len(args) > 0 && args[0] == "/Query" {
				return legacyCP949XML, nil, nil
			}
			if len(args) > 0 && args[0] == "/Delete" {
				legacyDeleteCalled = true
			}
			return nil, nil, errors.New("should not delete on legacy non-UTF-8 parse error")
		}
		resLegacy, legacyErr := daemon.UninstallAutoStart(context.Background(), krHome, "0.1.1", getenv, uhFn, legacyRunner)
		Expect(legacyErr).To(HaveOccurred())
		Expect(resLegacy.Removed).To(BeFalse())
		Expect(legacyDeleteCalled).To(BeFalse())
	})
})
