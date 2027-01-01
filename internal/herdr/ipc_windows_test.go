//go:build windows

package herdr_test

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/windows"

	"tether/internal/herdr"
)

func randPipeSuffix() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type testPipeAddr string

func (a testPipeAddr) Network() string { return "pipe" }
func (a testPipeAddr) String() string  { return string(a) }

type testPipeConn struct {
	h          windows.Handle
	addr       testPipeAddr
	closeEvent windows.Handle

	closeMu sync.Mutex
	closed  bool
	ioWG    sync.WaitGroup
	readMu  sync.Mutex
	writeMu sync.Mutex
}

func newTestPipeConn(h windows.Handle, path string) (*testPipeConn, error) {
	closeEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	return &testPipeConn{
		h:          h,
		addr:       testPipeAddr(path),
		closeEvent: closeEv,
	}, nil
}

func isTestPipeEOF(err error) bool {
	return errors.Is(err, windows.ERROR_BROKEN_PIPE) ||
		errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) ||
		errors.Is(err, windows.ERROR_NO_DATA)
}

func (c *testPipeConn) doOverlappedIO(isRead bool, p []byte) (int, error) {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return 0, net.ErrClosed
	}
	c.ioWG.Add(1)
	c.closeMu.Unlock()
	defer c.ioWG.Done()

	if len(p) == 0 {
		return 0, nil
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
	pinner.Pin(&p[0])
	defer pinner.Unpin()

	if isRead {
		err = windows.ReadFile(c.h, p, done, ol)
	} else {
		err = windows.WriteFile(c.h, p, done, ol)
	}
	if err == nil {
		return int(*done), nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		if isRead && isTestPipeEOF(err) {
			return int(*done), io.EOF
		}
		return int(*done), err
	}

	handles := []windows.Handle{ev, c.closeEvent}
	waitRes, waitErr := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
	switch {
	case waitErr != nil:
		_ = windows.CancelIoEx(c.h, ol)
		_ = windows.GetOverlappedResult(c.h, ol, done, true)
		return 0, waitErr
	case waitRes == windows.WAIT_OBJECT_0:
		resErr := windows.GetOverlappedResult(c.h, ol, done, false)
		if resErr != nil {
			if isRead && isTestPipeEOF(resErr) {
				return int(*done), io.EOF
			}
			return int(*done), resErr
		}
		return int(*done), nil
	case waitRes == windows.WAIT_OBJECT_0+1:
		_ = windows.CancelIoEx(c.h, ol)
		_ = windows.GetOverlappedResult(c.h, ol, done, true)
		return 0, net.ErrClosed
	default:
		_ = windows.CancelIoEx(c.h, ol)
		_ = windows.GetOverlappedResult(c.h, ol, done, true)
		return 0, fmt.Errorf("unexpected WaitForMultipleObjects result %d", waitRes)
	}
}

func (c *testPipeConn) Read(p []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()
	return c.doOverlappedIO(true, p)
}

func (c *testPipeConn) Write(p []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.doOverlappedIO(false, p)
}

func (c *testPipeConn) Close() error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	_ = windows.SetEvent(c.closeEvent)
	_ = windows.CancelIoEx(c.h, nil)
	c.closeMu.Unlock()

	c.ioWG.Wait()
	err := windows.CloseHandle(c.h)
	_ = windows.CloseHandle(c.closeEvent)
	return err
}

func (c *testPipeConn) LocalAddr() net.Addr                { return c.addr }
func (c *testPipeConn) RemoteAddr() net.Addr               { return c.addr }
func (c *testPipeConn) SetDeadline(_ time.Time) error      { return nil }
func (c *testPipeConn) SetReadDeadline(_ time.Time) error  { return nil }
func (c *testPipeConn) SetWriteDeadline(_ time.Time) error { return nil }

func makeTestPipeSA() (*windows.SecurityAttributes, error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	sid := tu.User.Sid.String()
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("O:%sD:P(A;;GA;;;SY)(A;;GA;;;%s)", sid, sid))
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}, nil
}

type testPipeListener struct {
	path       string
	pUTF16     *uint16
	sa         *windows.SecurityAttributes
	closeEvent windows.Handle

	mu       sync.Mutex
	closed   bool
	current  windows.Handle
	acceptWG sync.WaitGroup
}

func listenTestNamedPipe(pipePath string) *testPipeListener {
	GinkgoHelper()
	pUTF16, err := windows.UTF16PtrFromString(pipePath)
	Expect(err).NotTo(HaveOccurred())
	sa, err := makeTestPipeSA()
	Expect(err).NotTo(HaveOccurred())
	closeEv, err := windows.CreateEvent(nil, 1, 0, nil)
	Expect(err).NotTo(HaveOccurred())

	ln := &testPipeListener{
		path:       pipePath,
		pUTF16:     pUTF16,
		sa:         sa,
		closeEvent: closeEv,
	}
	DeferCleanup(func() { _ = ln.Close() })
	return ln
}

func (l *testPipeListener) createInstance() (windows.Handle, error) {
	return windows.CreateNamedPipe(
		l.pUTF16,
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		windows.PIPE_UNLIMITED_INSTANCES,
		64*1024,
		64*1024,
		5000,
		l.sa,
	)
}

func (l *testPipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, net.ErrClosed
	}
	h, err := l.createInstance()
	if err != nil {
		l.mu.Unlock()
		return nil, err
	}
	l.current = h
	l.acceptWG.Add(1)
	l.mu.Unlock()
	defer l.acceptWG.Done()

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		l.mu.Lock()
		if l.current == h {
			l.current = 0
		}
		l.mu.Unlock()
		_ = windows.CloseHandle(h)
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(ev) }()

	ol := new(windows.Overlapped)
	ol.HEvent = ev
	var pinner runtime.Pinner
	pinner.Pin(ol)
	defer pinner.Unpin()

	err = windows.ConnectNamedPipe(h, ol)
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		handles := []windows.Handle{ev, l.closeEvent}
		waitRes, waitErr := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		var dummy uint32
		if waitErr != nil {
			_ = windows.CancelIoEx(h, ol)
			_ = windows.GetOverlappedResult(h, ol, &dummy, true)
			l.mu.Lock()
			if l.current == h {
				l.current = 0
			}
			l.mu.Unlock()
			_ = windows.CloseHandle(h)
			return nil, waitErr
		}
		if waitRes == windows.WAIT_OBJECT_0+1 {
			_ = windows.CancelIoEx(h, ol)
			_ = windows.GetOverlappedResult(h, ol, &dummy, true)
			l.mu.Lock()
			if l.current == h {
				l.current = 0
			}
			l.mu.Unlock()
			_ = windows.CloseHandle(h)
			return nil, net.ErrClosed
		}
		err = windows.GetOverlappedResult(h, ol, &dummy, false)
	}

	l.mu.Lock()
	if l.current == h {
		l.current = 0
	}
	closed := l.closed
	l.mu.Unlock()

	if closed {
		_ = windows.CloseHandle(h)
		return nil, net.ErrClosed
	}
	if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	return newTestPipeConn(h, l.path)
}

func (l *testPipeListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	h := l.current
	_ = windows.SetEvent(l.closeEvent)
	l.mu.Unlock()

	if h != 0 {
		_ = windows.CancelIoEx(h, nil)
	}
	l.acceptWG.Wait()
	_ = windows.CloseHandle(l.closeEvent)
	return nil
}

func (l *testPipeListener) Addr() net.Addr { return testPipeAddr(l.path) }

func startMockCoreNamedPipe(pipePath, coreID string) {
	GinkgoHelper()
	ln := listenTestNamedPipe(pipePath)
	ready := make(chan struct{})
	go func() {
		close(ready)
		for {
			conn, err := ln.Accept()
			if err != nil {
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
						resp = `{"jsonrpc":"2.0","id":1,"result":{"generation":7,"protocol":1}}`
					case "server.status":
						resp = fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"result":{"core":{"id":%q},"pid":54321,"version":"0.1.23"}}`, coreID)
					default:
						resp = fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"error":{"code":-32601,"message":"unknown"}}`, req.ID)
					}
					if _, wErr := c.Write([]byte(resp + "\n")); wErr != nil {
						return
					}
				}
			}(conn)
		}
	}()
	<-ready
	Eventually(func() bool {
		pUTF16, err := windows.UTF16PtrFromString(pipePath)
		if err != nil {
			return false
		}
		var fd windows.Win32finddata
		h, err := windows.FindFirstFile(pUTF16, &fd)
		if err != nil {
			return false
		}
		_ = windows.FindClose(h)
		return true
	}, 2*time.Second, 10*time.Millisecond).Should(BeTrue())
}

var _ = Describe("Windows herdr-core (hc 0.1.23) and Airlock Dual IPC Bridge", func() {
	It("prioritizes core.json endpoints over default hc 0.1.23 Named Pipes and honors HC_SOCKET override", func() {
		sandbox := GinkgoT().TempDir()
		localAppData := filepath.Join(sandbox, "LocalAppData")
		appData := filepath.Join(sandbox, "AppData")
		sess := "s" + randPipeSuffix()
		user := "User" + randPipeSuffix()[:4]

		defaultPipe := fmt.Sprintf(`\\.\pipe\herdr-core-%s-%s.sock`, user, sess)
		coreJSONPipe := fmt.Sprintf(`\\.\pipe\tether-corejson-%s.sock`, randPipeSuffix())
		explicitPipe := fmt.Sprintf(`\\.\pipe\tether-explicit-%s.sock`, randPipeSuffix())

		startMockCoreNamedPipe(defaultPipe, "from-default-pipe")
		startMockCoreNamedPipe(coreJSONPipe, "from-core-json")
		startMockCoreNamedPipe(explicitPipe, "from-explicit-hc-socket")

		coreJSONPath := filepath.Join(localAppData, "herdr-core", sess, "core.json")
		Expect(os.MkdirAll(filepath.Dir(coreJSONPath), 0o700)).To(Succeed())
		coreJSONBody, err := json.Marshal(map[string]string{"socket": coreJSONPipe})
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(coreJSONPath, coreJSONBody, 0o600)).To(Succeed())

		envMap := map[string]string{
			"LOCALAPPDATA": localAppData,
			"APPDATA":      appData,
			"USERNAME":     `CORP\` + user,
			"USERPROFILE":  sandbox,
		}
		getenv := func(k string) string { return envMap[k] }

		// 1. core.json takes precedence over the default Named Pipe.
		res := herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.CoreID).To(Equal("from-core-json"))
		Expect(res.PID).To(Equal(54321))
		Expect(res.Version).To(Equal("0.1.23"))
		Expect(res.SocketPath).To(Equal(coreJSONPipe))

		// 2. Explicit HC_SOCKET overrides everything and never falls through when absent.
		envMap["HC_SOCKET"] = explicitPipe
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.CoreID).To(Equal("from-explicit-hc-socket"))
		Expect(res.SocketPath).To(Equal(explicitPipe))

		missingPipe := fmt.Sprintf(`\\.\pipe\tether-missing-%s.sock`, randPipeSuffix())
		envMap["HC_SOCKET"] = missingPipe
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeFalse())
		Expect(res.SocketPath).To(Equal(missingPipe))
		delete(envMap, "HC_SOCKET")

		// 3. Removing LOCALAPPDATA core.json falls back to APPDATA core.json ("pipe" key), then default hc 0.1.23 Named Pipe.
		Expect(os.Remove(coreJSONPath)).To(Succeed())
		appDataCoreJSON := filepath.Join(appData, "herdr-core", sess, "core.json")
		Expect(os.MkdirAll(filepath.Dir(appDataCoreJSON), 0o700)).To(Succeed())
		appDataBody, err := json.Marshal(map[string]string{"pipe": coreJSONPipe})
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(appDataCoreJSON, appDataBody, 0o600)).To(Succeed())

		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.CoreID).To(Equal("from-core-json"))

		// 4. Real hc 0.1.23 core.json (id/name/machine_id with NO socket key) falls through cleanly to default Named Pipe.
		Expect(os.Remove(appDataCoreJSON)).To(Succeed())
		realCoreJSONBody, err := json.Marshal(map[string]string{
			"id":         "core-meta-1",
			"name":       sess,
			"machine_id": "machine-win-1",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(coreJSONPath, realCoreJSONBody, 0o600)).To(Succeed())
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.CoreID).To(Equal("from-default-pipe"))
		Expect(res.SocketPath).To(Equal(defaultPipe))

		// 5. Removing LOCALAPPDATA core.json also resolves default hc 0.1.23 Named Pipe after stripping DOMAIN\.
		Expect(os.Remove(coreJSONPath)).To(Succeed())
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.CoreID).To(Equal("from-default-pipe"))
		Expect(res.SocketPath).To(Equal(defaultPipe))
	})

	It("accepts current user, SYSTEM, and BUILTIN\\Administrators while rejecting Users, Everyone, and nil for external pipe owner SIDs", func() {
		tu, err := windows.GetCurrentProcessToken().GetTokenUser()
		Expect(err).NotTo(HaveOccurred())
		userSID := tu.User.Sid

		systemSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
		Expect(err).NotTo(HaveOccurred())
		adminsSID, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
		Expect(err).NotTo(HaveOccurred())
		Expect(adminsSID.String()).To(Equal("S-1-5-32-544"))

		usersSID, err := windows.CreateWellKnownSid(windows.WinBuiltinUsersSid)
		Expect(err).NotTo(HaveOccurred())
		Expect(usersSID.String()).To(Equal("S-1-5-32-545"))

		worldSID, err := windows.CreateWellKnownSid(windows.WinWorldSid)
		Expect(err).NotTo(HaveOccurred())
		Expect(worldSID.String()).To(Equal("S-1-1-0"))

		Expect(herdr.VerifyExternalPipeOwnerSID(userSID, userSID, systemSID, adminsSID)).To(Succeed())
		Expect(herdr.VerifyExternalPipeOwnerSID(systemSID, userSID, systemSID, adminsSID)).To(Succeed())
		Expect(herdr.VerifyExternalPipeOwnerSID(adminsSID, userSID, systemSID, adminsSID)).To(Succeed())

		Expect(herdr.VerifyExternalPipeOwnerSID(usersSID, userSID, systemSID, adminsSID)).To(HaveOccurred())
		Expect(herdr.VerifyExternalPipeOwnerSID(worldSID, userSID, systemSID, adminsSID)).To(HaveOccurred())
		Expect(herdr.VerifyExternalPipeOwnerSID(nil, userSID, systemSID, adminsSID)).To(HaveOccurred())
	})

	It("enforces deterministic Windows AF_UNIX fallback path order (HC_SOCKET -> XDG_STATE_HOME -> LOCALAPPDATA -> APPDATA -> USERPROFILE\\.local\\state -> TempDir)", func() {
		dir := shortTempDir("tw")
		sess := "s" + randPipeSuffix()[:3]
		// Use a unique non-existent username so no live default Named Pipe matches.
		absentUser := "NoPipeUser" + randPipeSuffix()[:4]

		explicitSock := filepath.Join(dir, "e.sock")
		xdgSock := filepath.Join(dir, "x", "herdr-core", sess, sess+".sock")
		localAppSock := filepath.Join(dir, "l", "herdr-core", sess, sess+".sock")
		appDataSock := filepath.Join(dir, "a", "herdr-core", sess, sess+".sock")
		profileSock := filepath.Join(dir, ".local", "state", "herdr-core", sess, sess+".sock")
		tempDirSock := filepath.Join(os.TempDir(), "herdr-core", sess, sess+".sock")
		DeferCleanup(func() { _ = os.RemoveAll(filepath.Join(os.TempDir(), "herdr-core", sess)) })

		Expect(len(profileSock)).To(BeNumerically("<", 108), "profileSock exceeds Windows AF_UNIX sun_path budget: %q", profileSock)

		startMockCoreSocket(explicitSock, validMockCoreHandler)
		startMockCoreSocket(xdgSock, validMockCoreHandler)
		startMockCoreSocket(localAppSock, validMockCoreHandler)
		startMockCoreSocket(appDataSock, validMockCoreHandler)
		startMockCoreSocket(profileSock, validMockCoreHandler)
		startMockCoreSocket(tempDirSock, validMockCoreHandler)

		envMap := map[string]string{
			"USERNAME":       absentUser,
			"HC_SOCKET":      explicitSock,
			"XDG_STATE_HOME": filepath.Join(dir, "x"),
			"LOCALAPPDATA":   filepath.Join(dir, "l"),
			"APPDATA":        filepath.Join(dir, "a"),
			"USERPROFILE":    dir,
		}
		getenv := func(k string) string { return envMap[k] }

		// 1. HC_SOCKET wins first.
		res := herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.SocketPath).To(Equal(explicitSock))

		// 2. XDG_STATE_HOME.
		delete(envMap, "HC_SOCKET")
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.SocketPath).To(Equal(xdgSock))

		// 3. LOCALAPPDATA.
		delete(envMap, "XDG_STATE_HOME")
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.SocketPath).To(Equal(localAppSock))

		// 4. APPDATA.
		delete(envMap, "LOCALAPPDATA")
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.SocketPath).To(Equal(appDataSock))

		// 5. USERPROFILE\.local\state.
		delete(envMap, "APPDATA")
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.SocketPath).To(Equal(profileSock))

		// 6. os.TempDir().
		delete(envMap, "USERPROFILE")
		res = herdr.ProbeCoreReadiness(context.Background(), sess, getenv)
		Expect(res.Reachable).To(BeTrue(), "err=%s", res.Error)
		Expect(res.SocketPath).To(Equal(tempDirSock))
	})

	It("performs advisory CheckAirlockTakeoverLock over Named Pipe and preserves absence-never-blocks", func() {
		// Absence never blocks.
		missingPipe := fmt.Sprintf(`\\.\pipe\tether-airlock-absent-%s.sock`, randPipeSuffix())
		start := time.Now()
		Expect(herdr.CheckAirlockTakeoverLock(context.Background(), "default", "t1", func(k string) string {
			if k == "AIRLOCK_SOCKET" {
				return missingPipe
			}
			return ""
		})).To(Succeed())
		Expect(time.Since(start)).To(BeNumerically("<=", 2*time.Second))

		// Live Named Pipe HTTP server returning locked: true.
		airlockPipe := fmt.Sprintf(`\\.\pipe\tether-airlock-%s.sock`, randPipeSuffix())
		ln := listenTestNamedPipe(airlockPipe)
		var gotURI string
		var mu sync.Mutex
		srv := &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				gotURI = r.RequestURI
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"schema":"airlock.envelope/v1","ok":true,"data":{"pane":{"takeover":{"locked":true}}}}`))
			}),
		}
		go func() { _ = srv.Serve(ln) }()
		DeferCleanup(func() { _ = srv.Close() })

		Eventually(func() bool {
			pUTF16, err := windows.UTF16PtrFromString(airlockPipe)
			if err != nil {
				return false
			}
			var fd windows.Win32finddata
			h, err := windows.FindFirstFile(pUTF16, &fd)
			if err != nil {
				return false
			}
			_ = windows.FindClose(h)
			return true
		}, 2*time.Second, 10*time.Millisecond).Should(BeTrue())

		err := herdr.CheckAirlockTakeoverLock(context.Background(), "default", "t9", func(k string) string {
			if k == "AIRLOCK_SOCKET" {
				return airlockPipe
			}
			return ""
		})
		assertHerdrErr(err, "TAKEOVER_LOCKED")
		mu.Lock()
		Expect(gotURI).To(Equal("/api/v1/panes/" + url.PathEscape("core:default:t9")))
		mu.Unlock()
	})

	It("wraps Open commands in PowerShell with guarded UTF-8 prologue via buildCoreShellArgv", func() {
		wsRoot, realRepoDir, _, _ := setupTestWorkspace()
		var capturedArgs []string
		runner := func(_ context.Context, _ string, args []string, _ []string) ([]byte, []byte, error) {
			capturedArgs = append([]string{}, args...)
			return mustJSON(map[string]any{
				"address": "t77",
				"name":    "c-tether-win",
				"state":   "live",
				"cwd":     realRepoDir,
				"labels":  map[string]string{"owner": "tether", "subagent_pane": "1"},
			}), nil, nil
		}
		getenv := func(k string) string {
			if k == "TETHER_HERDR_APP_BIN" {
				return "none"
			}
			return ""
		}
		rt := herdr.NewCoreRuntime(getenv, runner)
		rt.SetCoreProbe(readyCoreProbe)
		rt.SetAirlockChecker(noopAirlock)

		_, err := rt.Open(context.Background(), herdr.OpenRequest{
			WorkspaceDir: realRepoDir,
			Name:         "win",
			Command:      "git status",
		}, []string{wsRoot}, testDefaultConfig(wsRoot))
		Expect(err).NotTo(HaveOccurred())

		sepIdx := -1
		for i, tok := range capturedArgs {
			if tok == "--" {
				sepIdx = i
				break
			}
		}
		Expect(sepIdx).To(BeNumerically(">=", 0))
		shellArgv := capturedArgs[sepIdx+1:]
		Expect(shellArgv).To(HaveLen(7))
		Expect(filepath.IsAbs(shellArgv[0])).To(BeTrue())
		shellBase := strings.ToLower(filepath.Base(shellArgv[0]))
		Expect(shellBase).To(Or(Equal("pwsh.exe"), Equal("powershell.exe")))
		Expect(shellArgv[1:6]).To(Equal([]string{"-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command"}))
		Expect(shellArgv[6]).To(ContainSubstring("try { [Console]::InputEncoding = $utf8; [Console]::OutputEncoding = $utf8 } catch {}; git status"))
	})
})
