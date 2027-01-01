//go:build windows

package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"tether/internal/config"
)

const (
	pipeBufferSize       = 64 * 1024
	pipeDefaultTimeoutMs = 5000

	// Win32 CreateFileW SQOS flags preventing rogue Named Pipe server token impersonation.
	securitySQOSPresent    = 0x00100000
	securityIdentification = 0x00010000
)

var (
	kernel32DLL       = windows.NewLazySystemDLL("kernel32.dll")
	procWaitNamedPipe = kernel32DLL.NewProc("WaitNamedPipeW")
)

type namedPipeAddr string

func (a namedPipeAddr) Network() string { return "pipe" }
func (a namedPipeAddr) String() string  { return string(a) }

type temporaryPipeError struct {
	err error
}

func (e *temporaryPipeError) Error() string   { return e.err.Error() }
func (e *temporaryPipeError) Timeout() bool   { return false }
func (e *temporaryPipeError) Temporary() bool { return true }
func (e *temporaryPipeError) Unwrap() error   { return e.err }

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

func currentUserAndSystemSIDs() (*windows.SID, *windows.SID, error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, nil, fmt.Errorf("get current process token user: %w", err)
	}
	if tu == nil || tu.User.Sid == nil {
		return nil, nil, errors.New("current process token returned nil user SID")
	}
	sysSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return nil, nil, fmt.Errorf("create SYSTEM well-known SID: %w", err)
	}
	return tu.User.Sid, sysSID, nil
}

func makePipeSecurityAttributes() (*windows.SecurityAttributes, error) {
	userSID, _, err := currentUserAndSystemSIDs()
	if err != nil {
		return nil, err
	}
	sidStr := userSID.String()
	sddl := fmt.Sprintf("O:%sD:P(A;;GA;;;SY)(A;;GA;;;%s)", sidStr, sidStr)
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, fmt.Errorf("parse named pipe SDDL %q: %w", sddl, err)
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}, nil
}

// VerifyPipeOwnerSID verifies that a Named Pipe's owner SID matches either the current user or Local SYSTEM.
func VerifyPipeOwnerSID(owner, currentUser, system *windows.SID) error {
	if owner == nil || !owner.IsValid() {
		return errors.New("named pipe owner SID is nil or invalid")
	}
	if currentUser != nil && currentUser.IsValid() && owner.Equals(currentUser) {
		return nil
	}
	if system != nil && system.IsValid() && owner.Equals(system) {
		return nil
	}
	return fmt.Errorf("named pipe owner SID %s does not match current user or SYSTEM", owner.String())
}

func verifyConnectedPipeOwner(h windows.Handle) error {
	userSID, systemSID, err := currentUserAndSystemSIDs()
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
	return VerifyPipeOwnerSID(ownerSID, userSID, systemSID)
}

type namedPipeListener struct {
	path       string
	pathUTF16  *uint16
	sa         *windows.SecurityAttributes
	closeEvent windows.Handle

	mu       sync.Mutex
	closed   bool
	nextPipe windows.Handle
	acceptWG sync.WaitGroup
}

func createPipeInstance(pathUTF16 *uint16, sa *windows.SecurityAttributes, first bool) (windows.Handle, error) {
	openMode := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED)
	if first {
		openMode |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	pipeMode := uint32(windows.PIPE_TYPE_BYTE | windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS)
	h, err := windows.CreateNamedPipe(
		pathUTF16,
		openMode,
		pipeMode,
		windows.PIPE_UNLIMITED_INSTANCES,
		pipeBufferSize,
		pipeBufferSize,
		pipeDefaultTimeoutMs,
		sa,
	)
	runtime.KeepAlive(sa)
	if err != nil {
		return 0, err
	}
	return h, nil
}

func listenControlPlane(home string) (net.Listener, func(), error) {
	pipePath := config.SocketPath(home)
	pathUTF16, err := windows.UTF16PtrFromString(pipePath)
	if err != nil {
		return nil, nil, err
	}
	sa, err := makePipeSecurityAttributes()
	if err != nil {
		return nil, nil, err
	}
	firstPipe, err := createPipeInstance(pathUTF16, sa, true)
	if err != nil {
		return nil, nil, fmt.Errorf("create first named pipe instance %s: %w", pipePath, err)
	}
	closeEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(firstPipe)
		return nil, nil, fmt.Errorf("create pipe listener close event: %w", err)
	}

	ln := &namedPipeListener{
		path:       pipePath,
		pathUTF16:  pathUTF16,
		sa:         sa,
		closeEvent: closeEvent,
		nextPipe:   firstPipe,
	}
	cleanup := func() {
		_ = ln.Close()
	}
	return ln, cleanup, nil
}

func (l *namedPipeListener) isClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

func (l *namedPipeListener) storeNextPipe(h windows.Handle) {
	l.mu.Lock()
	if l.closed || l.nextPipe != 0 {
		l.mu.Unlock()
		_ = windows.CloseHandle(h)
		return
	}
	l.nextPipe = h
	l.mu.Unlock()
}

func (l *namedPipeListener) preCreateNextPipe() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return net.ErrClosed
	}
	if l.nextPipe != 0 {
		l.mu.Unlock()
		return nil
	}
	l.mu.Unlock()

	nextH, err := createPipeInstance(l.pathUTF16, l.sa, false)
	if err != nil {
		if l.isClosed() {
			return net.ErrClosed
		}
		return fmt.Errorf("create next named pipe instance %s: %w", l.path, err)
	}
	l.storeNextPipe(nextH)
	if l.isClosed() {
		return net.ErrClosed
	}
	return nil
}

func (l *namedPipeListener) recycleOrReplacePipe(h windows.Handle) error {
	if dErr := windows.DisconnectNamedPipe(h); dErr == nil {
		l.storeNextPipe(h)
		if l.isClosed() {
			return net.ErrClosed
		}
		return nil
	}
	err := l.preCreateNextPipe()
	_ = windows.CloseHandle(h)
	return err
}

func (l *namedPipeListener) acceptOnce() (net.Conn, bool, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, false, net.ErrClosed
	}
	h := l.nextPipe
	l.nextPipe = 0
	l.mu.Unlock()

	if h == 0 {
		var err error
		h, err = createPipeInstance(l.pathUTF16, l.sa, false)
		if err != nil {
			if l.isClosed() {
				return nil, false, net.ErrClosed
			}
			return nil, false, &temporaryPipeError{err: fmt.Errorf("create named pipe instance %s: %w", l.path, err)}
		}
		if l.isClosed() {
			_ = windows.CloseHandle(h)
			return nil, false, net.ErrClosed
		}
	}

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		l.storeNextPipe(h)
		if l.isClosed() {
			return nil, false, net.ErrClosed
		}
		return nil, false, &temporaryPipeError{err: fmt.Errorf("create connect event: %w", err)}
	}
	defer func() { _ = windows.CloseHandle(ev) }()

	ol := new(windows.Overlapped)
	ol.HEvent = ev
	dummy := new(uint32)

	var pinner runtime.Pinner
	pinner.Pin(ol)
	pinner.Pin(dummy)
	defer pinner.Unpin()

	err = windows.ConnectNamedPipe(h, ol)
	switch {
	case err == nil || errors.Is(err, windows.ERROR_PIPE_CONNECTED):
		if pErr := l.preCreateNextPipe(); pErr != nil {
			_ = windows.CloseHandle(h)
			if errors.Is(pErr, net.ErrClosed) {
				return nil, false, net.ErrClosed
			}
			return nil, false, &temporaryPipeError{err: pErr}
		}
		conn, cErr := newNamedPipeConn(h, l.path)
		if cErr != nil {
			if l.isClosed() {
				return nil, false, net.ErrClosed
			}
			return nil, false, &temporaryPipeError{err: cErr}
		}
		return conn, false, nil

	case errors.Is(err, windows.ERROR_NO_DATA):
		if rErr := l.recycleOrReplacePipe(h); rErr != nil {
			if errors.Is(rErr, net.ErrClosed) {
				return nil, false, net.ErrClosed
			}
			return nil, false, &temporaryPipeError{err: rErr}
		}
		return nil, true, nil

	case errors.Is(err, windows.ERROR_IO_PENDING):
		handles := []windows.Handle{ev, l.closeEvent}
		waitRes, waitErr := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		if waitErr != nil || waitRes != windows.WAIT_OBJECT_0 {
			_ = windows.CancelIoEx(h, ol)
			_ = windows.GetOverlappedResult(h, ol, dummy, true)
			_ = windows.CloseHandle(h)
			if waitErr != nil && !l.isClosed() {
				return nil, false, &temporaryPipeError{err: fmt.Errorf("wait for named pipe client: %w", waitErr)}
			}
			return nil, false, net.ErrClosed
		}
		resErr := windows.GetOverlappedResult(h, ol, dummy, false)
		if resErr != nil {
			if errors.Is(resErr, windows.ERROR_NO_DATA) {
				if rErr := l.recycleOrReplacePipe(h); rErr != nil {
					if errors.Is(rErr, net.ErrClosed) {
						return nil, false, net.ErrClosed
					}
					return nil, false, &temporaryPipeError{err: rErr}
				}
				return nil, true, nil
			}
			_ = windows.CloseHandle(h)
			if l.isClosed() {
				return nil, false, net.ErrClosed
			}
			return nil, false, &temporaryPipeError{err: fmt.Errorf("connect named pipe result: %w", resErr)}
		}
		if pErr := l.preCreateNextPipe(); pErr != nil {
			_ = windows.CloseHandle(h)
			if errors.Is(pErr, net.ErrClosed) {
				return nil, false, net.ErrClosed
			}
			return nil, false, &temporaryPipeError{err: pErr}
		}
		conn, cErr := newNamedPipeConn(h, l.path)
		if cErr != nil {
			if l.isClosed() {
				return nil, false, net.ErrClosed
			}
			return nil, false, &temporaryPipeError{err: cErr}
		}
		return conn, false, nil

	default:
		_ = windows.CloseHandle(h)
		if l.isClosed() {
			return nil, false, net.ErrClosed
		}
		return nil, false, &temporaryPipeError{err: fmt.Errorf("connect named pipe: %w", err)}
	}
}

func (l *namedPipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, net.ErrClosed
	}
	l.acceptWG.Add(1)
	l.mu.Unlock()
	defer l.acceptWG.Done()

	for {
		conn, retry, err := l.acceptOnce()
		if retry {
			continue
		}
		return conn, err
	}
}

func (l *namedPipeListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	if l.nextPipe != 0 {
		_ = windows.CloseHandle(l.nextPipe)
		l.nextPipe = 0
	}
	closeEv := l.closeEvent
	l.mu.Unlock()

	_ = windows.SetEvent(closeEv)
	l.acceptWG.Wait()
	_ = windows.CloseHandle(closeEv)
	return nil
}

func (l *namedPipeListener) Addr() net.Addr {
	return namedPipeAddr(l.path)
}

type namedPipeConn struct {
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

func newNamedPipeConn(h windows.Handle, path string) (*namedPipeConn, error) {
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
	return &namedPipeConn{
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

func (c *namedPipeConn) getDeadline(isRead bool) time.Time {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	if isRead {
		return c.readDeadline
	}
	return c.writeDeadline
}

func (c *namedPipeConn) doOverlappedIO(isRead bool, p []byte) (int, error) {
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

func (c *namedPipeConn) Read(p []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	return c.doOverlappedIO(true, p)
}

func (c *namedPipeConn) Write(p []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.doOverlappedIO(false, p)
}

func (c *namedPipeConn) Close() error {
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
	// CloseHandle directly (without DisconnectNamedPipe) preserves unread NPFS response bytes for the client until EOF.
	err := windows.CloseHandle(c.handle)
	_ = windows.CloseHandle(c.closeEvent)
	_ = windows.CloseHandle(c.readDeadlineEvent)
	_ = windows.CloseHandle(c.writeDeadlineEvent)
	return err
}

func (c *namedPipeConn) LocalAddr() net.Addr  { return c.addr }
func (c *namedPipeConn) RemoteAddr() net.Addr { return c.addr }

func (c *namedPipeConn) SetDeadline(t time.Time) error {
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

func (c *namedPipeConn) SetReadDeadline(t time.Time) error {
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

func (c *namedPipeConn) SetWriteDeadline(t time.Time) error {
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
			return newNamedPipeConn(h, endpoint)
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

// NewControlPlaneHTTPClient builds an HTTP client bound strictly to the local Windows Named Pipe control plane.
func NewControlPlaneHTTPClient(endpoint string, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialNamedPipeVerified(ctx, endpoint)
		},
		DisableKeepAlives: true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}

func controlPlaneExistsReadOnly(home string) bool {
	pipeUTF16, err := windows.UTF16PtrFromString(config.SocketPath(home))
	if err != nil {
		return false
	}
	err = waitNamedPipe(pipeUTF16, 1)
	if err == nil || errors.Is(err, windows.ERROR_SEM_TIMEOUT) {
		return true
	}
	return false
}

// ProbeControlPlaneRunningReadOnly checks whether a live tether daemon responds on the Windows Named Pipe without mutating files.
func ProbeControlPlaneRunningReadOnly(home string) bool {
	if !controlPlaneExistsReadOnly(home) {
		return false
	}
	client := NewControlPlaneHTTPClient(config.SocketPath(home), 500*time.Millisecond)
	req, err := http.NewRequest(http.MethodGet, "http://unix/v1/status", nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func cleanupDeadControlPlaneRemnants(home string) {
	if _, statErr := os.Lstat(config.RunDir(home)); statErr == nil {
		_ = os.Remove(config.PIDPath(home))
	}
}

func deadControlPlanePaths(home string) []string {
	return []string{config.PIDPath(home)}
}
