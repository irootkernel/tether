package herdr_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/herdr"
)

func shortTempDir(prefix string) string {
	GinkgoHelper()
	dir, err := os.MkdirTemp(config.ShortTempDir(), prefix)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func startMockCoreSocket(sockPath string, handler func(id int, method string) string) {
	GinkgoHelper()
	Expect(os.MkdirAll(filepath.Dir(sockPath), 0o700)).To(Succeed())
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
					resp := handler(req.ID, req.Method)
					if _, writeErr := c.Write([]byte(resp + "\n")); writeErr != nil {
						return
					}
				}
			}(conn)
		}
	}()
}

func validMockCoreHandler(id int, method string) string {
	switch method {
	case "hello":
		return `{"jsonrpc":"2.0","id":1,"result":{"generation":42,"protocol":1}}`
	case "server.status":
		return `{"jsonrpc":"2.0","id":2,"result":{"core":{"id":"core-abc123"},"pid":12345,"version":"0.1.23"}}`
	default:
		return `{"jsonrpc":"2.0","id":` + string(rune('0'+id)) + `,"error":{"code":-32601,"message":"method not found"}}`
	}
}

var _ = Describe("Non-starting AF_UNIX herdr-core readiness probe", func() {
	It("succeeds on valid hello -> server.status handshake", func() {
		dir := shortTempDir("th-cp-")
		sock := filepath.Join(dir, "default.sock")
		startMockCoreSocket(sock, validMockCoreHandler)

		res := herdr.ProbeCoreReadiness(context.Background(), "", func(k string) string {
			if k == "HC_SOCKET" {
				return sock
			}
			return ""
		})
		Expect(res.Reachable).To(BeTrue())
		Expect(res.CoreID).To(Equal("core-abc123"))
		Expect(res.PID).To(Equal(12345))
		Expect(res.Version).To(Equal("0.1.23"))
		Expect(res.SocketPath).To(Equal(sock))
	})

	It("fails closed on invalid hello generation, missing core.id, or non-positive pid", func() {
		dir := shortTempDir("th-cb-")

		badGenSock := filepath.Join(dir, "badgen.sock")
		startMockCoreSocket(badGenSock, func(_ int, method string) string {
			if method == "hello" {
				return `{"jsonrpc":"2.0","id":1,"result":{"generation":"not-a-number"}}`
			}
			return `{"jsonrpc":"2.0","id":2,"result":{"core":{"id":"c1"},"pid":1}}`
		})
		res := herdr.ProbeCoreReadiness(context.Background(), "", func(k string) string {
			if k == "HC_SOCKET" {
				return badGenSock
			}
			return ""
		})
		Expect(res.Reachable).To(BeFalse())
		Expect(res.Error).To(ContainSubstring("generation"))

		badStatusSock := filepath.Join(dir, "badst.sock")
		startMockCoreSocket(badStatusSock, func(_ int, method string) string {
			if method == "hello" {
				return `{"jsonrpc":"2.0","id":1,"result":{"generation":1}}`
			}
			return `{"jsonrpc":"2.0","id":2,"result":{"core":{"id":""},"pid":0}}`
		})
		res = herdr.ProbeCoreReadiness(context.Background(), "", func(k string) string {
			if k == "HC_SOCKET" {
				return badStatusSock
			}
			return ""
		})
		Expect(res.Reachable).To(BeFalse())
		Expect(res.Error).To(ContainSubstring("core.id"))

		errSock := filepath.Join(dir, "err.sock")
		startMockCoreSocket(errSock, func(_ int, _ string) string {
			return `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"boom"}}`
		})
		res = herdr.ProbeCoreReadiness(context.Background(), "", func(k string) string {
			if k == "HC_SOCKET" {
				return errSock
			}
			return ""
		})
		Expect(res.Reachable).To(BeFalse())
		Expect(res.Error).To(ContainSubstring("JSON-RPC error"))
	})

	It("rejects symlinked sockets and non-socket regular files", func() {
		dir := shortTempDir("th-cs-")
		realSock := filepath.Join(dir, "real.sock")
		startMockCoreSocket(realSock, validMockCoreHandler)

		linkSock := filepath.Join(dir, "link.sock")
		symErr := os.Symlink(realSock, linkSock)
		if runtime.GOOS != "windows" {
			Expect(symErr).NotTo(HaveOccurred())
		}
		if symErr == nil {
			res := herdr.ProbeCoreReadiness(context.Background(), "", func(k string) string {
				if k == "HC_SOCKET" {
					return linkSock
				}
				return ""
			})
			Expect(res.Reachable).To(BeFalse())
			Expect(res.Error).To(ContainSubstring("symlink"))
		}

		regular := filepath.Join(dir, "not-a-sock")
		Expect(os.WriteFile(regular, []byte("x"), 0o600)).To(Succeed())
		res := herdr.ProbeCoreReadiness(context.Background(), "", func(k string) string {
			if k == "HC_SOCKET" {
				return regular
			}
			return ""
		})
		Expect(res.Reachable).To(BeFalse())
		Expect(res.Error).To(ContainSubstring("not a Unix domain socket"))
	})

	It("enforces 5-level socket precedence and never falls through explicit HC_SOCKET", func() {
		if runtime.GOOS != "darwin" {
			Skip("darwin-specific 5-level AF_UNIX precedence is verified on macOS")
		}
		dir := shortTempDir("th-c5-")
		xdgStateSock := filepath.Join(dir, "xdg", "herdr-core", "default", "default.sock")
		localStateSock := filepath.Join(dir, "home", ".local", "state", "herdr-core", "default", "default.sock")
		macSock := filepath.Join(dir, "home", "Library", "Application Support", "herdr-core", "default", "default.sock")
		runSock := filepath.Join(dir, "run", "herdr-core", "default", "default.sock")
		missingExplicit := filepath.Join(dir, "missing.sock")

		startMockCoreSocket(runSock, validMockCoreHandler)
		startMockCoreSocket(macSock, validMockCoreHandler)
		startMockCoreSocket(localStateSock, validMockCoreHandler)
		startMockCoreSocket(xdgStateSock, validMockCoreHandler)

		envMap := map[string]string{
			"XDG_STATE_HOME":  filepath.Join(dir, "xdg"),
			"HOME":            filepath.Join(dir, "home"),
			"XDG_RUNTIME_DIR": filepath.Join(dir, "run"),
		}
		getenv := func(k string) string { return envMap[k] }

		// Level 1: explicit HC_SOCKET fails without falling through to levels 2-5.
		envMap["HC_SOCKET"] = missingExplicit
		res := herdr.ProbeCoreReadiness(context.Background(), "", getenv)
		Expect(res.Reachable).To(BeFalse())
		Expect(res.SocketPath).To(Equal(missingExplicit))

		// Level 2: XDG_STATE_HOME.
		delete(envMap, "HC_SOCKET")
		res = herdr.ProbeCoreReadiness(context.Background(), "", getenv)
		Expect(res.Reachable).To(BeTrue())
		Expect(res.SocketPath).To(Equal(xdgStateSock))

		// Level 3: $HOME/.local/state.
		delete(envMap, "XDG_STATE_HOME")
		res = herdr.ProbeCoreReadiness(context.Background(), "", getenv)
		Expect(res.Reachable).To(BeTrue())
		Expect(res.SocketPath).To(Equal(localStateSock))

		// Level 4: macOS Library/Application Support.
		Expect(os.Remove(localStateSock)).To(Succeed())
		res = herdr.ProbeCoreReadiness(context.Background(), "", getenv)
		Expect(res.Reachable).To(BeTrue())
		Expect(res.SocketPath).To(Equal(macSock))

		// Level 5: XDG_RUNTIME_DIR.
		Expect(os.Remove(macSock)).To(Succeed())
		res = herdr.ProbeCoreReadiness(context.Background(), "", getenv)
		Expect(res.Reachable).To(BeTrue())
		Expect(res.SocketPath).To(Equal(runSock))
	})

	It("gates CoreRuntime operations with HERDR_CORE_UNAVAILABLE before invoking hc", func() {
		wsRoot, _, _, _ := setupTestWorkspace()
		dir := shortTempDir("th-cg-")
		missingSock := filepath.Join(dir, "absent.sock")

		hcCalled := false
		runner := func(_ context.Context, _ string, _ []string, _ []string) ([]byte, []byte, error) {
			hcCalled = true
			return nil, nil, nil
		}
		rt := herdr.NewCoreRuntime(func(k string) string {
			if k == "HC_SOCKET" {
				return missingSock
			}
			return ""
		}, runner)
		ctx := context.Background()
		roots := []string{wsRoot}

		_, err := rt.DiscoverActiveSessions(ctx, testDefaultConfig(wsRoot))
		assertHerdrErr(err, "HERDR_CORE_UNAVAILABLE")

		_, _, err = rt.List(ctx, "", roots, testDefaultConfig(wsRoot))
		assertHerdrErr(err, "HERDR_CORE_UNAVAILABLE")

		_, err = rt.Open(ctx, herdr.OpenRequest{WorkspaceDir: wsRoot, Name: "rev-1"}, roots, testDefaultConfig(wsRoot))
		assertHerdrErr(err, "HERDR_CORE_UNAVAILABLE")

		_, err = rt.Read(ctx, herdr.ReadRequest{Target: "t1"}, roots, testDefaultConfig(wsRoot))
		assertHerdrErr(err, "HERDR_CORE_UNAVAILABLE")

		_, err = rt.Send(ctx, herdr.SendRequest{Target: "t1", Input: "hi"}, roots, testDefaultConfig(wsRoot))
		assertHerdrErr(err, "HERDR_CORE_UNAVAILABLE")

		_, err = rt.Close(ctx, herdr.CloseRequest{Target: "t1"}, roots, testDefaultConfig(wsRoot))
		assertHerdrErr(err, "HERDR_CORE_UNAVAILABLE")

		Expect(hcCalled).To(BeFalse())
		if runtime.GOOS == "darwin" {
			Expect(strings.HasPrefix(missingSock, "/tmp/")).To(BeTrue())
		} else {
			Expect(filepath.IsAbs(missingSock)).To(BeTrue())
		}
	})
})
