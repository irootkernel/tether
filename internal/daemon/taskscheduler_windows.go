//go:build windows

package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"tether/internal/config"
)

const (
	// TaskSchedulerName is the canonical Windows Task Scheduler logon task path for tether.
	TaskSchedulerName = `\RootKernel\Tether`
)

func schtasksBin(getenv func(string) string) string {
	if getenv != nil {
		if b := strings.TrimSpace(getenv("TETHER_SCHTASKS_BIN")); b != "" {
			return b
		}
	}
	return "schtasks.exe"
}

func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func currentTaskUserID(getenv func(string) string) string {
	if cur, err := user.Current(); err == nil && strings.TrimSpace(cur.Username) != "" {
		return strings.TrimSpace(cur.Username)
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	u := strings.TrimSpace(getenv("USERNAME"))
	if u == "" {
		return ""
	}
	if dom := strings.TrimSpace(getenv("USERDOMAIN")); dom != "" {
		return dom + `\` + u
	}
	return u
}

func quoteWinArg(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\n\v\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			slashes++
		case '"':
			for j := 0; j < slashes*2+1; j++ {
				b.WriteByte('\\')
			}
			b.WriteByte('"')
			slashes = 0
		default:
			for j := 0; j < slashes; j++ {
				b.WriteByte('\\')
			}
			b.WriteByte(s[i])
			slashes = 0
		}
	}
	for j := 0; j < slashes*2; j++ {
		b.WriteByte('\\')
	}
	b.WriteByte('"')
	return b.String()
}

func parseWinArgs(s string) []string {
	var args []string
	i := 0
	n := len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		var b strings.Builder
		inQuotes := false
		for i < n {
			if !inQuotes && (s[i] == ' ' || s[i] == '\t') {
				break
			}
			if s[i] == '\\' {
				slashes := 0
				for i < n && s[i] == '\\' {
					slashes++
					i++
				}
				if i < n && s[i] == '"' {
					for j := 0; j < slashes/2; j++ {
						b.WriteByte('\\')
					}
					if slashes%2 == 1 {
						b.WriteByte('"')
						i++
					} else {
						inQuotes = !inQuotes
						i++
					}
				} else {
					for j := 0; j < slashes; j++ {
						b.WriteByte('\\')
					}
				}
				continue
			}
			if s[i] == '"' {
				if inQuotes && i+1 < n && s[i+1] == '"' {
					b.WriteByte('"')
					i += 2
					continue
				}
				inQuotes = !inQuotes
				i++
				continue
			}
			b.WriteByte(s[i])
			i++
		}
		args = append(args, b.String())
	}
	return args
}

func extractHomeFromWinArgs(argLine string) (string, bool) {
	toks := parseWinArgs(argLine)
	for i := 0; i < len(toks); i++ {
		if toks[i] == "--home" && i+1 < len(toks) {
			return toks[i+1], true
		}
		if strings.HasPrefix(toks[i], "--home=") {
			return strings.TrimPrefix(toks[i], "--home="), true
		}
	}
	return "", false
}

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

func decodeUTF16(data []byte, order binary.ByteOrder) string {
	u16 := make([]uint16, len(data)/2)
	for i := range u16 {
		u16[i] = order.Uint16(data[2*i : 2*i+2])
	}
	return string(utf16.Decode(u16))
}

func looksLikeBOMLessUTF16LE(raw []byte) bool {
	if len(raw) < 4 || len(raw)%2 != 0 {
		return false
	}
	limit := len(raw)
	if limit > 64 {
		limit = 64
	}
	pairs := limit / 2
	oddNuls := 0
	evenNuls := 0
	for i := 0; i < pairs; i++ {
		if raw[2*i] == 0 {
			evenNuls++
		}
		if raw[2*i+1] == 0 {
			oddNuls++
		}
	}
	return evenNuls == 0 && oddNuls > 0 && oddNuls >= pairs/2
}

func isUTF16XML(raw []byte) bool {
	if len(raw) >= 2 && ((raw[0] == 0xFF && raw[1] == 0xFE) || (raw[0] == 0xFE && raw[1] == 0xFF)) {
		return true
	}
	return looksLikeBOMLessUTF16LE(raw)
}

func taskHomeHash(home string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(home))))
	return hex.EncodeToString(sum[:8])
}

func decodeTaskSchedulerXML(raw []byte) string {
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return string(raw[3:])
	}
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		return decodeUTF16(raw[2:], binary.LittleEndian)
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		return decodeUTF16(raw[2:], binary.BigEndian)
	}
	if looksLikeBOMLessUTF16LE(raw) {
		return decodeUTF16(raw, binary.LittleEndian)
	}
	return string(raw)
}

// BuildTaskSchedulerXML renders the Windows Task Scheduler 1.2 UTF-16LE (with BOM) XML definition for `tether daemon run`.
func BuildTaskSchedulerXML(exePath, tetherHome, _ /* userHome */, userID string) []byte {
	cleanHome := filepath.Clean(tetherHome)
	trimmedUserID := strings.TrimSpace(userID)
	conhostPath := filepath.Join(firstNonEmptyStr(os.Getenv("SystemRoot"), `C:\Windows`), "System32", "conhost.exe")
	execArgs := "--headless " + quoteWinArg(exePath) + " daemon run --home " + quoteWinArg(cleanHome) + " --daemon-log"

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-16"?>` + "\n")
	b.WriteString(`<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">` + "\n")
	b.WriteString("  <RegistrationInfo>\n")
	_, _ = fmt.Fprintf(&b, "    <Description>Tether Remote MCP Daemon (home: %s, home_sha256: %s)</Description>\n", xmlEscape(cleanHome), taskHomeHash(cleanHome))
	_, _ = fmt.Fprintf(&b, "    <URI>%s</URI>\n", xmlEscape(TaskSchedulerName))
	b.WriteString("  </RegistrationInfo>\n")
	b.WriteString("  <Triggers>\n")
	b.WriteString("    <LogonTrigger>\n")
	b.WriteString("      <Enabled>true</Enabled>\n")
	if trimmedUserID != "" {
		_, _ = fmt.Fprintf(&b, "      <UserId>%s</UserId>\n", xmlEscape(trimmedUserID))
	}
	b.WriteString("    </LogonTrigger>\n")
	b.WriteString("  </Triggers>\n")
	b.WriteString("  <Principals>\n")
	b.WriteString(`    <Principal id="Author">` + "\n")
	b.WriteString("      <LogonType>InteractiveToken</LogonType>\n")
	b.WriteString("      <RunLevel>LeastPrivilege</RunLevel>\n")
	b.WriteString("    </Principal>\n")
	b.WriteString("  </Principals>\n")
	b.WriteString("  <Settings>\n")
	b.WriteString("    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>\n")
	b.WriteString("    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>\n")
	b.WriteString("    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>\n")
	b.WriteString("    <AllowHardTerminate>true</AllowHardTerminate>\n")
	b.WriteString("    <StartWhenAvailable>true</StartWhenAvailable>\n")
	b.WriteString("    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>\n")
	b.WriteString("    <AllowStartOnDemand>true</AllowStartOnDemand>\n")
	b.WriteString("    <Enabled>true</Enabled>\n")
	b.WriteString("    <Hidden>true</Hidden>\n")
	b.WriteString("    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>\n")
	b.WriteString("    <RestartOnFailure>\n")
	b.WriteString("      <Interval>PT1M</Interval>\n")
	b.WriteString("      <Count>3</Count>\n")
	b.WriteString("    </RestartOnFailure>\n")
	b.WriteString("  </Settings>\n")
	b.WriteString(`  <Actions Context="Author">` + "\n")
	b.WriteString("    <Exec>\n")
	_, _ = fmt.Fprintf(&b, "      <Command>%s</Command>\n", xmlEscape(conhostPath))
	_, _ = fmt.Fprintf(&b, "      <Arguments>%s</Arguments>\n", xmlEscape(execArgs))
	_, _ = fmt.Fprintf(&b, "      <WorkingDirectory>%s</WorkingDirectory>\n", xmlEscape(cleanHome))
	b.WriteString("    </Exec>\n")
	b.WriteString("  </Actions>\n")
	b.WriteString("</Task>\n")
	return encodeUTF16LEWithBOM(b.String())
}

type taskSchedulerXML struct {
	XMLName          xml.Name `xml:"Task"`
	RegistrationInfo struct {
		Description string `xml:"Description"`
	} `xml:"RegistrationInfo"`
	Actions struct {
		Exec []struct {
			Command          string `xml:"Command"`
			Arguments        string `xml:"Arguments"`
			WorkingDirectory string `xml:"WorkingDirectory"`
		} `xml:"Exec"`
	} `xml:"Actions"`
}

func decodeTaskXMLString(xmlText string, doc *taskSchedulerXML) error {
	dec := xml.NewDecoder(strings.NewReader(xmlText))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(strings.TrimSpace(charset)) {
		case "utf-8", "utf8", "utf-16", "utf16", "utf-16le", "utf-16be", "us-ascii", "ascii":
			return input, nil
		default:
			return nil, fmt.Errorf("unsupported XML charset %q", charset)
		}
	}
	return dec.Decode(doc)
}

func extractTaskHomeHash(desc string) (hash string, present bool, err error) {
	const marker = "home_sha256:"
	lower := strings.ToLower(desc)
	idx := strings.LastIndex(lower, marker)
	if idx < 0 {
		return "", false, nil
	}
	rest := strings.TrimSpace(lower[idx+len(marker):])
	if end := strings.IndexAny(rest, "), \t\r\n"); end >= 0 {
		rest = rest[:end]
	}
	if len(rest) != 16 {
		return "", true, errors.New("parse task scheduler XML: malformed home_sha256 marker")
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", true, errors.New("parse task scheduler XML: malformed home_sha256 marker")
		}
	}
	return rest, true, nil
}

func hasASCIIPrefixFold(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		a := s[i]
		b := prefix[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

func taskXMLMatchesHome(rawXML []byte, home string) (bool, error) {
	decoded := strings.TrimSpace(decodeTaskSchedulerXML(rawXML))
	nonUTF8 := !isUTF16XML(rawXML) && !utf8.ValidString(decoded)
	usedLossyDecode := false

	var doc taskSchedulerXML
	if err := decodeTaskXMLString(decoded, &doc); err != nil {
		if !nonUTF8 {
			return false, fmt.Errorf("parse task scheduler XML: %w", err)
		}
		usedLossyDecode = true
		doc = taskSchedulerXML{}
		if retryErr := decodeTaskXMLString(strings.ToValidUTF8(decoded, "\uFFFD"), &doc); retryErr != nil {
			return false, fmt.Errorf("parse task scheduler XML: %w", retryErr)
		}
	} else if nonUTF8 {
		usedLossyDecode = true
	}

	desc := strings.TrimSpace(doc.RegistrationInfo.Description)
	foundHash, hasHash, hashErr := extractTaskHomeHash(desc)
	if hashErr != nil {
		return false, hashErr
	}
	if hasHash {
		return strings.EqualFold(foundHash, taskHomeHash(home)), nil
	}
	if usedLossyDecode {
		return false, errors.New("parse task scheduler XML: non-UTF-8 XML missing home_sha256 marker")
	}

	cleanHome := filepath.Clean(home)
	const descPrefix = "Tether Remote MCP Daemon (home: "
	if len(desc) > len(descPrefix)+1 && hasASCIIPrefixFold(desc, descPrefix) && strings.HasSuffix(desc, ")") {
		descHome := strings.TrimSpace(desc[len(descPrefix) : len(desc)-1])
		if descHome != "" && strings.EqualFold(filepath.Clean(descHome), cleanHome) {
			return true, nil
		}
	}

	for _, ex := range doc.Actions.Exec {
		if wd := strings.TrimSpace(ex.WorkingDirectory); wd != "" {
			if strings.EqualFold(filepath.Clean(wd), cleanHome) {
				return true, nil
			}
		}
		if argHome, ok := extractHomeFromWinArgs(ex.Arguments); ok && strings.TrimSpace(argHome) != "" {
			if strings.EqualFold(filepath.Clean(argHome), cleanHome) {
				return true, nil
			}
		}
	}
	return false, nil
}

func isSchtasksExitStatus1(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if ctx != nil && ctx.Err() != nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, exec.ErrNotFound) ||
		errors.Is(err, os.ErrNotExist) ||
		errors.Is(err, os.ErrPermission) {
		return false
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode() == 1
	}
	return strings.TrimSpace(strings.ToLower(err.Error())) == "exit status 1"
}

func taskListedInCSV(raw []byte, taskName string) (bool, error) {
	decoded := strings.ToValidUTF8(decodeTaskSchedulerXML(raw), "\uFFFD")
	r := csv.NewReader(strings.NewReader(decoded))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if len(rec) > 0 && strings.EqualFold(strings.TrimSpace(rec[0]), taskName) {
			return true, nil
		}
	}
}

func queryTaskSchedulerForHome(ctx context.Context, home string, getenv func(string) string, runner CommandRunner) (bool, error) {
	if runner == nil {
		runner = DefaultCommandRunner
	}
	if ctx == nil {
		ctx = context.Background()
	}
	bin := schtasksBin(getenv)
	env := ScrubEnv(os.Environ())
	stdout, stderr, err := runner(ctx, bin, []string{"/Query", "/TN", TaskSchedulerName, "/XML"}, env)
	if err != nil {
		if isSchtasksExitStatus1(ctx, err) {
			csvOut, _, csvErr := runner(ctx, bin, []string{"/Query", "/FO", "CSV", "/NH"}, env)
			if csvErr == nil {
				if exists, parseErr := taskListedInCSV(csvOut, TaskSchedulerName); parseErr == nil && !exists {
					return false, nil
				}
			}
		}
		if msg := strings.TrimSpace(string(stderr)); msg != "" {
			return false, fmt.Errorf("schtasks /Query failed (%s): %w", msg, err)
		}
		return false, fmt.Errorf("schtasks /Query failed: %w", err)
	}
	if len(bytes.TrimSpace(stdout)) == 0 {
		return false, nil
	}
	return taskXMLMatchesHome(stdout, home)
}

func randomTempSuffix() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("%d", os.Getpid())
}

// StartManaged starts tether as a detached background daemon on Windows.
func StartManaged(_ context.Context, home, version, exePath, listenOverride string, _ func(string) string, _ func() (string, error), _ CommandRunner) (StatusInfo, bool, error) {
	return StartBackground(home, version, exePath, listenOverride)
}

// StopManaged stops the running tether daemon cleanly on Windows.
func StopManaged(_ context.Context, home, version string, _ func(string) string, _ func() (string, error), _ CommandRunner) (StatusInfo, bool, error) {
	return StopBackground(home, version)
}

// RestartManaged stops and restarts the tether daemon cleanly via StopBackground + StartBackground on Windows.
func RestartManaged(_ context.Context, home, version, exePath, listenOverride string, _ func(string) string, _ func() (string, error), _ CommandRunner) (StatusInfo, error) {
	if _, _, err := StopBackground(home, version); err != nil {
		return StatusInfo{}, err
	}
	st, _, err := StartBackground(home, version, exePath, listenOverride)
	return st, err
}

// AutoStartInstallErrorCode returns the canonical error code for auto-start installation failures on Windows.
func AutoStartInstallErrorCode() string {
	return "TASKSCHEDULER_INSTALL_FAILED"
}

// AutoStartUninstallErrorCode returns the canonical error code for auto-start uninstallation failures on Windows.
func AutoStartUninstallErrorCode() string {
	return "TASKSCHEDULER_UNINSTALL_FAILED"
}

// AutoStartPromptText returns the interactive setup prompt for Windows Task Scheduler installation.
func AutoStartPromptText() string {
	return `Install Windows Task Scheduler logon auto-start task (\RootKernel\Tether)? [Y/n]: `
}

// AutoStartInstallFields returns platform-specific JSON fields for `tether daemon install --json`.
func AutoStartInstallFields(res AutoStartResult) map[string]any {
	return map[string]any{
		"task_name": res.Path,
	}
}

// AutoStartUninstallFields returns platform-specific JSON fields for `tether daemon uninstall --json`.
func AutoStartUninstallFields(res AutoStartResult) map[string]any {
	return map[string]any{
		"task_removed": res.Removed,
		"task_name":    res.Path,
	}
}

// AutoStartInstalledMessage formats the human-readable output after installing auto-start on Windows.
func AutoStartInstalledMessage(res AutoStartResult) string {
	return fmt.Sprintf("installed Task Scheduler task %s (pid=%d, listen=%s)\n", res.Path, res.Status.PID, res.Status.ListenAddr)
}

// AutoStartUninstalledMessage formats the human-readable output after uninstalling auto-start on Windows.
func AutoStartUninstalledMessage(res AutoStartResult) string {
	if !res.Removed {
		return fmt.Sprintf("no matching Task Scheduler task %s removed for this home\n", res.Path)
	}
	return fmt.Sprintf("uninstalled Task Scheduler task %s\n", res.Path)
}

// AutoStartInstallWarning formats a non-fatal warning when interactive auto-start setup fails on Windows.
func AutoStartInstallWarning(err error) string {
	return fmt.Sprintf("tether: warning: Task Scheduler install failed (%v)\n", err)
}

// IsAutoStartInstalledForHome reports whether the Windows Task Scheduler task is installed for home.
func IsAutoStartInstalledForHome(home string, getenv func(string) string, _ func() (string, error)) (string, bool) {
	installed, err := queryTaskSchedulerForHome(context.Background(), home, getenv, DefaultCommandRunner)
	if err != nil {
		return TaskSchedulerName, false
	}
	return TaskSchedulerName, installed
}

// InstallAutoStart creates the Windows Task Scheduler logon task and ensures the daemon is running for home.
func InstallAutoStart(ctx context.Context, home, version, exePath string, getenv func(string) string, userHomeDir func() (string, error), runner CommandRunner) (AutoStartResult, error) {
	res := AutoStartResult{
		Label:     TaskSchedulerName,
		Path:      TaskSchedulerName,
		ErrorCode: AutoStartInstallErrorCode(),
	}
	if runner == nil {
		runner = DefaultCommandRunner
	}
	if userHomeDir == nil {
		userHomeDir = os.UserHomeDir
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if ctx == nil {
		ctx = context.Background()
	}

	uh, err := userHomeDir()
	if err != nil || strings.TrimSpace(uh) == "" {
		return res, fmt.Errorf("resolve user home: %w", err)
	}
	if exePath == "" {
		exePath, err = os.Executable()
		if err != nil {
			return res, fmt.Errorf("resolve executable: %w", err)
		}
	}
	if resolvedExe, evalErr := config.ResolveRealPath(exePath); evalErr == nil {
		exePath = resolvedExe
	}

	if err := config.EnsureHomeDirs(home, "run", "logs"); err != nil {
		return res, err
	}

	xmlBytes := BuildTaskSchedulerXML(exePath, home, uh, currentTaskUserID(getenv))
	tmpXMLPath := filepath.Join(config.RunDir(home), "task-"+randomTempSuffix()+".xml")
	if err := config.WriteFileAtomic0600(tmpXMLPath, xmlBytes); err != nil {
		return res, fmt.Errorf("write temporary task scheduler XML: %w", err)
	}
	defer func() { _ = os.Remove(tmpXMLPath) }()

	bin := schtasksBin(getenv)
	env := ScrubEnv(os.Environ())
	if _, stderr, createErr := runner(ctx, bin, []string{"/Create", "/TN", TaskSchedulerName, "/XML", tmpXMLPath, "/F"}, env); createErr != nil {
		msg := firstNonEmptyStr(string(stderr), createErr.Error())
		return res, fmt.Errorf("schtasks /Create failed: %s", msg)
	}

	st, probeErr := ProbeStatus(home, version)
	if probeErr != nil || st.ServiceState != "running" {
		st, _, err = StartBackground(home, version, exePath, "")
		if err != nil {
			return res, err
		}
	}
	res.Status = st
	return res, nil
}

// UninstallAutoStart removes the Windows Task Scheduler task if installed for home and stops the running daemon.
func UninstallAutoStart(ctx context.Context, home, version string, getenv func(string) string, _ func() (string, error), runner CommandRunner) (AutoStartResult, error) {
	res := AutoStartResult{
		Label:     TaskSchedulerName,
		Path:      TaskSchedulerName,
		ErrorCode: AutoStartUninstallErrorCode(),
	}
	if runner == nil {
		runner = DefaultCommandRunner
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if ctx == nil {
		ctx = context.Background()
	}

	installed, queryErr := queryTaskSchedulerForHome(ctx, home, getenv, runner)
	if queryErr != nil {
		return res, fmt.Errorf("query task scheduler task %s: %w", TaskSchedulerName, queryErr)
	}

	removed := false
	if installed {
		bin := schtasksBin(getenv)
		env := ScrubEnv(os.Environ())
		if _, stderr, delErr := runner(ctx, bin, []string{"/Delete", "/TN", TaskSchedulerName, "/F"}, env); delErr != nil {
			msg := firstNonEmptyStr(string(stderr), delErr.Error())
			return res, fmt.Errorf("schtasks /Delete failed: %s", msg)
		}
		removed = true
	}

	_, _, _ = StopBackground(home, version)
	res.Removed = removed
	return res, nil
}
