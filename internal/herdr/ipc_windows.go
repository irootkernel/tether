//go:build windows

package herdr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	maxCoreJSONBytes = 64 * 1024

	// Win32 NTFS reparse tags for AF_UNIX sockets, symlinks, and mount points/junctions.
	ioReparseTagAFUnix     uint32 = 0x80000023
	ioReparseTagSymlink    uint32 = 0xA000000C
	ioReparseTagMountPoint uint32 = 0xA0000003

	// Win32 CreateFileW SQOS flags preventing rogue Named Pipe server token impersonation.
	securitySQOSPresent    uint32 = 0x00100000
	securityIdentification uint32 = 0x00010000

	powerShellUTF8Prologue = "$utf8 = [System.Text.UTF8Encoding]::new($false); $OutputEncoding = $utf8; try { [Console]::InputEncoding = $utf8; [Console]::OutputEncoding = $utf8 } catch {}; "
)

var (
	kernel32DLL       = windows.NewLazySystemDLL("kernel32.dll")
	procWaitNamedPipe = kernel32DLL.NewProc("WaitNamedPipeW")
)

func configureHiddenCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow: true,
	}
}

func isNamedPipePath(p string) bool {
	return len(p) >= 9 && strings.EqualFold(p[:9], `\\.\pipe\`)
}

func isNotExistErr(err error) bool {
	return errors.Is(err, os.ErrNotExist) ||
		errors.Is(err, windows.ERROR_FILE_NOT_FOUND) ||
		errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
}

func resolveWindowsUsername(getenv func(string) string) string {
	u := ""
	if getenv != nil {
		u = strings.TrimSpace(getenv("USERNAME"))
	}
	if u == "" {
		if cur, err := user.Current(); err == nil {
			u = strings.TrimSpace(cur.Username)
		}
	}
	if idx := strings.LastIndexAny(u, `\/`); idx >= 0 {
		u = strings.TrimSpace(u[idx+1:])
	}
	return u
}

func readCoreJSONEndpoint(path string) string {
	if strings.TrimSpace(path) == "" || strings.ContainsAny(path, "*?") {
		return ""
	}
	pUTF16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	h, err := windows.CreateFile(
		pUTF16,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return ""
	}
	f := os.NewFile(uintptr(h), path)
	if f == nil {
		_ = windows.CloseHandle(h)
		return ""
	}
	defer func() { _ = f.Close() }()

	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return ""
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return ""
	}
	size := (uint64(info.FileSizeHigh) << 32) | uint64(info.FileSizeLow)
	if size == 0 || size > maxCoreJSONBytes {
		return ""
	}

	raw, err := io.ReadAll(io.LimitReader(f, maxCoreJSONBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxCoreJSONBytes {
		return ""
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	for _, key := range []string{"socket", "pipe", "ipc", "endpoint"} {
		valRaw, ok := doc[key]
		if !ok {
			continue
		}
		var s string
		if err := json.Unmarshal(valRaw, &s); err == nil {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

// coreSocketCandidates resolves Windows herdr-core (hc 0.1.23+) Named Pipe and AF_UNIX candidates.
// When HC_SOCKET is explicitly set, only that single candidate is returned.
func coreSocketCandidates(session string, getenv func(string) string) (candidates []string, explicit bool) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if sock := strings.TrimSpace(getenv("HC_SOCKET")); sock != "" {
		return []string{sock}, true
	}

	sess := firstNonEmpty(session, getenv("HC_SESSION"), DefaultSessionName)
	seen := make(map[string]struct{})
	addUnique := func(cand string) {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			return
		}
		if _, dup := seen[cand]; dup {
			return
		}
		seen[cand] = struct{}{}
		candidates = append(candidates, cand)
	}

	localAppData := strings.TrimSpace(getenv("LOCALAPPDATA"))
	appData := strings.TrimSpace(getenv("APPDATA"))

	// 1. Live hc 0.1.23 core.json discovery (read-only, <= 64 KiB, non-reparse regular file).
	if localAppData != "" {
		if ep := readCoreJSONEndpoint(filepath.Join(localAppData, "herdr-core", sess, "core.json")); ep != "" {
			addUnique(ep)
		}
	}
	if appData != "" {
		if ep := readCoreJSONEndpoint(filepath.Join(appData, "herdr-core", sess, "core.json")); ep != "" {
			addUnique(ep)
		}
	}

	// 2. Live hc 0.1.23 Windows default Named Pipe: \\.\pipe\herdr-core-<username>-<sess>.sock.
	if username := resolveWindowsUsername(getenv); username != "" {
		addUnique(fmt.Sprintf(`\\.\pipe\herdr-core-%s-%s.sock`, username, sess))
		if lower := strings.ToLower(username); lower != username {
			addUnique(fmt.Sprintf(`\\.\pipe\herdr-core-%s-%s.sock`, lower, sess))
		}
	}

	// 3. Windows AF_UNIX .sock fallbacks.
	if xdgState := strings.TrimSpace(getenv("XDG_STATE_HOME")); xdgState != "" && filepath.IsAbs(xdgState) {
		addUnique(filepath.Join(xdgState, "herdr-core", sess, sess+".sock"))
	}
	if localAppData != "" {
		addUnique(filepath.Join(localAppData, "herdr-core", sess, sess+".sock"))
	}
	if appData != "" {
		addUnique(filepath.Join(appData, "herdr-core", sess, sess+".sock"))
	}
	if userHome := firstNonEmpty(getenv("USERPROFILE"), getenv("HOME")); userHome != "" {
		addUnique(filepath.Join(userHome, ".local", "state", "herdr-core", sess, sess+".sock"))
	}
	addUnique(filepath.Join(os.TempDir(), "herdr-core", sess, sess+".sock"))

	return candidates, false
}

func probeNamedPipeExistsReadOnly(pipePath string) error {
	if !isNamedPipePath(pipePath) {
		return fmt.Errorf("invalid named pipe path %q", pipePath)
	}
	if strings.ContainsAny(pipePath, "*?") {
		return fmt.Errorf("named pipe path %q contains invalid wildcard characters", pipePath)
	}
	pUTF16, err := windows.UTF16PtrFromString(pipePath)
	if err != nil {
		return err
	}
	var findData windows.Win32finddata
	h, err := windows.FindFirstFile(pUTF16, &findData)
	if err != nil {
		return err
	}
	_ = windows.FindClose(h)
	return nil
}

func validateWindowsUnixSocket(sockPath string) error {
	if strings.ContainsAny(sockPath, "*?") {
		return fmt.Errorf("herdr-core socket path %q contains invalid wildcard characters", sockPath)
	}
	fi, err := os.Lstat(sockPath)
	if err != nil {
		return fmt.Errorf("herdr-core socket %q is not accessible: %w", sockPath, err)
	}
	pUTF16, err := windows.UTF16PtrFromString(sockPath)
	if err != nil {
		return fmt.Errorf("herdr-core socket %q invalid path: %w", sockPath, err)
	}
	var findData windows.Win32finddata
	h, findErr := windows.FindFirstFile(pUTF16, &findData)
	if findErr == nil {
		_ = windows.FindClose(h)
		if findData.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			switch findData.Reserved0 {
			case ioReparseTagSymlink:
				return fmt.Errorf("refusing symlinked herdr-core socket %q", sockPath)
			case ioReparseTagMountPoint:
				return fmt.Errorf("refusing mount point herdr-core socket %q", sockPath)
			case ioReparseTagAFUnix:
				return nil
			default:
				return fmt.Errorf("refusing unsupported reparse point herdr-core socket %q (tag 0x%08x)", sockPath, findData.Reserved0)
			}
		}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlinked herdr-core socket %q", sockPath)
	}
	if fi.Mode()&os.ModeSocket != 0 {
		return nil
	}
	return fmt.Errorf("herdr-core socket path %q is not a Unix domain socket", sockPath)
}

func resolveCoreSocket(session string, getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	candidates, explicit := coreSocketCandidates(session, getenv)
	for _, cand := range candidates {
		if isNamedPipePath(cand) {
			if err := probeNamedPipeExistsReadOnly(cand); err != nil {
				if explicit {
					return cand, fmt.Errorf("herdr-core named pipe %q is not accessible: %w", cand, err)
				}
				continue
			}
			return cand, nil
		}
		err := validateWindowsUnixSocket(cand)
		if err != nil {
			if explicit || !isNotExistErr(err) {
				return cand, err
			}
			continue
		}
		return cand, nil
	}
	return "", fmt.Errorf("no running herdr-core endpoint found for session %q", firstNonEmpty(session, getenv("HC_SESSION"), DefaultSessionName))
}

type namedPipeAddr string

func (a namedPipeAddr) Network() string { return "pipe" }
func (a namedPipeAddr) String() string  { return string(a) }

func waitNamedPipe(pipeName *uint16, timeoutMs uint32) error {
	r1, _, callErr := procWaitNamedPipe.Call(
		uintptr(unsafe.Pointer(pipeName)),
		uintptr(timeoutMs),
	)
	if r1 == 0 {
		if callErr != nil {
			return callErr
		}
		return windows.ERROR_FILE_NOT_FOUND
	}
	return nil
}

func currentUserSystemAndAdminsSIDs() (*windows.SID, *windows.SID, *windows.SID, error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("get current process token user: %w", err)
	}
	if tu == nil || tu.User.Sid == nil {
		return nil, nil, nil, errors.New("current process token returned nil user SID")
	}
	sysSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create SYSTEM well-known SID: %w", err)
	}
	adminSID, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create BUILTIN\\Administrators well-known SID: %w", err)
	}
	return tu.User.Sid, sysSID, adminSID, nil
}

// VerifyExternalPipeOwnerSID verifies that an external herdr-core or airlock Named Pipe's owner SID
// matches the current user, Local SYSTEM, or BUILTIN\Administrators (non-admin processes cannot
// squat a pipe owned by BUILTIN\Administrators; live hc 0.1.23 pipes created under an elevated
// Administrator token are owned by S-1-5-32-544).
func VerifyExternalPipeOwnerSID(owner, currentUser, system, admins *windows.SID) error {
	if owner == nil || !owner.IsValid() {
		return errors.New("named pipe owner SID is nil or invalid")
	}
	if currentUser != nil && currentUser.IsValid() && owner.Equals(currentUser) {
		return nil
	}
	if system != nil && system.IsValid() && owner.Equals(system) {
		return nil
	}
	if admins != nil && admins.IsValid() && owner.Equals(admins) {
		return nil
	}
	return fmt.Errorf("named pipe owner SID %s does not match current user, SYSTEM, or BUILTIN\\Administrators", owner.String())
}

func verifyConnectedPipeOwner(h windows.Handle) error {
	userSID, systemSID, adminSID, err := currentUserSystemAndAdminsSIDs()
	if err != nil {
		return err
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("query named pipe owner SID: %w", err)
	}
	if sd == nil {
		return errors.New("named pipe returned nil security descriptor")
	}
	defer runtime.KeepAlive(sd)

	ownerSID, _, err := sd.Owner()
	if err != nil {
		return fmt.Errorf("extract named pipe owner SID: %w", err)
	}
	return VerifyExternalPipeOwnerSID(ownerSID, userSID, systemSID, adminSID)
}

type namedPipeClientConn struct {
	handle             windows.Handle
	addr               namedPipeAddr
	closeEvent         windows.Handle
	readDeadlineEvent  windows.Handle
	writeDeadlineEvent windows.Handle

	closeMu sync.Mutex
	closed  bool
	ioWG    sync.WaitGroup

	readMu        sync.Mutex
	writeMu       sync.Mutex
	deadlineMu    sync.Mutex
	readDeadline  time.Time
	writeDeadline time.Time
}

func newNamedPipeClientConn(h windows.Handle, path string) (*namedPipeClientConn, error) {
	closeEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("create pipe close event: %w", err)
	}
	readDlEv, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(closeEv)
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("create pipe read deadline event: %w", err)
	}
	writeDlEv, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(readDlEv)
		_ = windows.CloseHandle(closeEv)
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("create pipe write deadline event: %w", err)
	}
	return &namedPipeClientConn{
		handle:             h,
		addr:               namedPipeAddr(path),
		closeEvent:         closeEv,
		readDeadlineEvent:  readDlEv,
		writeDeadlineEvent: writeDlEv,
	}, nil
}

func isPipeEOF(err error) bool {
	return errors.Is(err, windows.ERROR_BROKEN_PIPE) ||
		errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) ||
		errors.Is(err, windows.ERROR_NO_DATA)
}

func (c *namedPipeClientConn) getDeadline(isRead bool) time.Time {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	if isRead {
		return c.readDeadline
	}
	return c.writeDeadline
}

func (c *namedPipeClientConn) doOverlappedIO(isRead bool, p []byte) (int, error) {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return 0, net.ErrClosed
	}
	c.ioWG.Add(1)
	c.closeMu.Unlock()
	defer c.ioWG.Done()

	if dl := c.getDeadline(isRead); !dl.IsZero() && !time.Now().Before(dl) {
		return 0, os.ErrDeadlineExceeded
	}

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = windows.CloseHandle(ev) }()

	ol := new(windows.Overlapped)
	ol.HEvent = ev
	done := new(uint32)

	var pinner runtime.Pinner
	pinner.Pin(ol)
	pinner.Pin(done)
	if len(p) > 0 {
		pinner.Pin(&p[0])
	}
	defer pinner.Unpin()

	if isRead {
		err = windows.ReadFile(c.handle, p, done, ol)
	} else {
		err = windows.WriteFile(c.handle, p, done, ol)
	}
	if err == nil {
		return int(*done), nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		if isRead && isPipeEOF(err) {
			return int(*done), io.EOF
		}
		return int(*done), err
	}

	dlEvent := c.writeDeadlineEvent
	if isRead {
		dlEvent = c.readDeadlineEvent
	}

	for {
		dl := c.getDeadline(isRead)
		waitMs := uint32(windows.INFINITE)
		if !dl.IsZero() {
			rem := time.Until(dl)
			if rem <= 0 {
				_ = windows.CancelIoEx(c.handle, ol)
				resErr := windows.GetOverlappedResult(c.handle, ol, done, true)
				if resErr == nil {
					return int(*done), nil
				}
				return 0, os.ErrDeadlineExceeded
			}
			ms := rem.Milliseconds()
			if ms < 1 {
				ms = 1
			}
			if ms > 0x7fffffff {
				ms = 0x7fffffff
			}
			waitMs = uint32(ms)
		}

		handles := []windows.Handle{ev, c.closeEvent, dlEvent}
		waitRes, waitErr := windows.WaitForMultipleObjects(handles, false, waitMs)
		switch {
		case waitErr != nil:
			_ = windows.CancelIoEx(c.handle, ol)
			_ = windows.GetOverlappedResult(c.handle, ol, done, true)
			return 0, waitErr
		case waitRes == windows.WAIT_OBJECT_0:
			resErr := windows.GetOverlappedResult(c.handle, ol, done, false)
			if resErr != nil {
				if isRead && isPipeEOF(resErr) {
					return int(*done), io.EOF
				}
				return int(*done), resErr
			}
			return int(*done), nil
		case waitRes == windows.WAIT_OBJECT_0+1:
			_ = windows.CancelIoEx(c.handle, ol)
			_ = windows.GetOverlappedResult(c.handle, ol, done, true)
			return 0, net.ErrClosed
		case waitRes == windows.WAIT_OBJECT_0+2:
			continue
		case waitRes == uint32(windows.WAIT_TIMEOUT):
			continue
		default:
			_ = windows.CancelIoEx(c.handle, ol)
			_ = windows.GetOverlappedResult(c.handle, ol, done, true)
			return 0, fmt.Errorf("unexpected WaitForMultipleObjects result %d", waitRes)
		}
	}
}

func (c *namedPipeClientConn) Read(p []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	return c.doOverlappedIO(true, p)
}

func (c *namedPipeClientConn) Write(p []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.doOverlappedIO(false, p)
}

func (c *namedPipeClientConn) Close() error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	_ = windows.SetEvent(c.closeEvent)
	_ = windows.CancelIoEx(c.handle, nil)
	c.closeMu.Unlock()

	c.ioWG.Wait()
	// CloseHandle only (never DisconnectNamedPipe).
	err := windows.CloseHandle(c.handle)
	_ = windows.CloseHandle(c.closeEvent)
	_ = windows.CloseHandle(c.readDeadlineEvent)
	_ = windows.CloseHandle(c.writeDeadlineEvent)
	return err
}

func (c *namedPipeClientConn) LocalAddr() net.Addr  { return c.addr }
func (c *namedPipeClientConn) RemoteAddr() net.Addr { return c.addr }

func (c *namedPipeClientConn) SetDeadline(t time.Time) error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return net.ErrClosed
	}
	c.deadlineMu.Lock()
	c.readDeadline = t
	c.writeDeadline = t
	c.deadlineMu.Unlock()
	_ = windows.SetEvent(c.readDeadlineEvent)
	_ = windows.SetEvent(c.writeDeadlineEvent)
	return nil
}

func (c *namedPipeClientConn) SetReadDeadline(t time.Time) error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return net.ErrClosed
	}
	c.deadlineMu.Lock()
	c.readDeadline = t
	c.deadlineMu.Unlock()
	_ = windows.SetEvent(c.readDeadlineEvent)
	return nil
}

func (c *namedPipeClientConn) SetWriteDeadline(t time.Time) error {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return net.ErrClosed
	}
	c.deadlineMu.Lock()
	c.writeDeadline = t
	c.deadlineMu.Unlock()
	_ = windows.SetEvent(c.writeDeadlineEvent)
	return nil
}

func dialNamedPipeVerified(ctx context.Context, endpoint string) (net.Conn, error) {
	if strings.ContainsAny(endpoint, "*?") {
		return nil, fmt.Errorf("named pipe endpoint %q contains invalid wildcard characters", endpoint)
	}
	pipeUTF16, err := windows.UTF16PtrFromString(endpoint)
	if err != nil {
		return nil, err
	}

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h, err := windows.CreateFile(
			pipeUTF16,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|securitySQOSPresent|securityIdentification,
			0,
		)
		if err == nil {
			if verifyErr := verifyConnectedPipeOwner(h); verifyErr != nil {
				_ = windows.CloseHandle(h)
				return nil, verifyErr
			}
			return newNamedPipeClientConn(h, endpoint)
		}
		if errors.Is(err, windows.ERROR_PIPE_BUSY) {
			waitMs := uint32(50)
			if dl, ok := ctx.Deadline(); ok {
				rem := time.Until(dl)
				if rem <= 0 {
					return nil, context.DeadlineExceeded
				}
				if ms := rem.Milliseconds(); ms < int64(waitMs) {
					if ms < 1 {
						ms = 1
					}
					waitMs = uint32(ms)
				}
			}
			_ = waitNamedPipe(pipeUTF16, waitMs)
			continue
		}
		return nil, fmt.Errorf("dial named pipe %s: %w", endpoint, err)
	}
}

func dialWindowsIPC(ctx context.Context, endpoint string) (net.Conn, error) {
	if isNamedPipePath(endpoint) {
		return dialNamedPipeVerified(ctx, endpoint)
	}
	var d net.Dialer
	return d.DialContext(ctx, "unix", endpoint)
}

func dialCoreIPC(ctx context.Context, sockPath string) (net.Conn, error) {
	return dialWindowsIPC(ctx, sockPath)
}

func resolveAirlockSocket(getenv func(string) string) string {
	if getenv == nil {
		getenv = os.Getenv
	}
	if sock := strings.TrimSpace(getenv("AIRLOCK_SOCKET")); sock != "" {
		return sock
	}
	if ah := strings.TrimSpace(getenv("AIRLOCK_HOME")); ah != "" {
		return filepath.Join(ah, "run", "airlock.sock")
	}
	if rkh := strings.TrimSpace(getenv("ROOT_KERNEL_HOME")); rkh != "" {
		return filepath.Join(rkh, "airlock", "run", "airlock.sock")
	}
	if home := firstNonEmpty(getenv("USERPROFILE"), getenv("HOME")); home != "" {
		return filepath.Join(home, ".root-kernel", "airlock", "run", "airlock.sock")
	}
	return ""
}

func isUsableAirlockEndpoint(sockPath string) bool {
	if sockPath == "" {
		return false
	}
	if isNamedPipePath(sockPath) {
		return probeNamedPipeExistsReadOnly(sockPath) == nil
	}
	return validateWindowsUnixSocket(sockPath) == nil
}

func dialAirlockIPC(ctx context.Context, sockPath string) (net.Conn, error) {
	return dialWindowsIPC(ctx, sockPath)
}

func buildCoreShellArgv(cmdText string) []string {
	var shell string
	if p, err := exec.LookPath("pwsh.exe"); err == nil && strings.TrimSpace(p) != "" {
		shell = p
	} else if p, err := exec.LookPath("powershell.exe"); err == nil && strings.TrimSpace(p) != "" {
		shell = p
	} else {
		shell = filepath.Join(firstNonEmpty(os.Getenv("SystemRoot"), `C:\Windows`), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	}
	return []string{
		shell,
		"-NoLogo",
		"-NoProfile",
		"-ExecutionPolicy",
		"Bypass",
		"-Command",
		powerShellUTF8Prologue + cmdText,
	}
}
