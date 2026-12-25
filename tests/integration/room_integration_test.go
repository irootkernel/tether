package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/app"
	"tether/internal/cli"
	"tether/internal/daemon"
	"tether/internal/oauth"
	"tether/internal/room"
)

func startPairedTestDaemon() (string, string, func(string) string, func()) {
	GinkgoHelper()
	home := newShortHome()
	getenv := func(k string) string {
		if k == "TETHER_HOME" {
			return home
		}
		return ""
	}

	hooks, err := app.BuildDaemonHooks(home, cli.Version)
	Expect(err).NotTo(HaveOccurred())

	readyCh := make(chan daemon.StatusInfo, 1)
	hooks.OnReady = func(st daemon.StatusInfo) {
		readyCh <- st
	}

	ctx, cancel := context.WithCancel(context.Background())
	runErrCh := make(chan error, 1)
	go func() {
		defer GinkgoRecover()
		runErrCh <- daemon.Run(ctx, home, cli.Version, "127.0.0.1:0", hooks)
	}()

	var st daemon.StatusInfo
	select {
	case st = <-readyCh:
	case err := <-runErrCh:
		cancel()
		Fail("daemon exited before ready: " + err.Error())
	case <-time.After(5 * time.Second):
		cancel()
		Fail("daemon did not reach running state")
	}

	cleanup := func() {
		cancel()
		Expect(<-runErrCh).NotTo(HaveOccurred())
	}

	baseURL := "http" + "://" + st.ListenAddr
	cbURI := "http" + "://127.0.0.1:59111/cb"
	var out, errBuf bytes.Buffer
	Expect(cli.RunWithEnv([]string{"oauth", "init-client", "--redirect-uri", cbURI, "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
	var initEnv struct {
		Data oauth.InitClientResult `json:"data"`
	}
	_ = json.Unmarshal(out.Bytes(), &initEnv)

	out.Reset()
	errBuf.Reset()
	Expect(cli.RunWithEnv([]string{"oauth", "pair", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
	var pairEnv struct {
		Data oauth.PairWindowResult `json:"data"`
	}
	_ = json.Unmarshal(out.Bytes(), &pairEnv)

	verifier := "room_int_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz123"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	authResp, err := noRedirect.PostForm(baseURL+"/oauth/authorize", url.Values{
		"response_type":         {"code"},
		"client_id":             {initEnv.Data.ClientID},
		"redirect_uri":          {cbURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"pairing_code":          {pairEnv.Data.PairingCode},
	})
	Expect(err).NotTo(HaveOccurred())
	_ = authResp.Body.Close()
	loc, _ := url.Parse(authResp.Header.Get("Location"))
	code := loc.Query().Get("code")

	tokResp, err := http.PostForm(baseURL+"/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {cbURI},
		"client_id":     {initEnv.Data.ClientID},
		"client_secret": {initEnv.Data.ClientSecret},
		"code_verifier": {verifier},
	})
	Expect(err).NotTo(HaveOccurred())
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(tokResp.Body).Decode(&tok)
	_ = tokResp.Body.Close()

	return baseURL, tok.AccessToken, getenv, cleanup
}

func callMCPRoomTool(baseURL, token, toolName string, args map[string]any) room.PollResponse {
	GinkgoHelper()
	rpcBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", bytes.NewReader(rpcBody))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = resp.Body.Close() }()
	var rpcResp struct {
		Result struct {
			IsError           bool              `json:"isError"`
			StructuredContent room.PollResponse `json:"structuredContent"`
		} `json:"result"`
	}
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	Expect(json.Unmarshal(buf.Bytes(), &rpcResp)).To(Succeed(), buf.String())
	Expect(rpcResp.Result.IsError).To(BeFalse(), buf.String())
	return rpcResp.Result.StructuredContent
}

var _ = Describe("Rendezvous room HTTP MCP and local UDS transport integration", func() {
	It("exchanges bounded two-party room turns across Streamable HTTP MCP and local 0600 UDS", func() {
		baseURL, token, getenv, cleanup := startPairedTestDaemon()
		defer cleanup()

		const roomSlug = "int-room-bridge"
		const rounds = 2

		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer GinkgoRecover()
			defer wg.Done()
			seq := 0
			for round := 1; round <= rounds; round++ {
				res := callMCPRoomTool(baseURL, token, "room_turn", map[string]any{
					"room":       roomSlug,
					"handle":     "gemini-remote",
					"body":       fmt.Sprintf("gemini proposal round %d", round),
					"after_seq":  seq,
					"max_rounds": rounds,
					"wait_sec":   10,
				})
				for res.Status == "peer_thinking" {
					res = callMCPRoomTool(baseURL, token, "room_wait", map[string]any{
						"room":      roomSlug,
						"after_seq": res.CurrentSeq,
						"wait_sec":  10,
					})
				}
				if round < rounds {
					Expect(res.Status).To(Equal("turn_received"))
				} else {
					Expect(res.Status).To(Equal("concluded"))
				}
				seq = res.CurrentSeq
			}
		}()

		go func() {
			defer GinkgoRecover()
			defer wg.Done()
			seq := 0
			for round := 1; round <= rounds; round++ {
				var out, errBuf bytes.Buffer
				code := cli.RunWithEnv([]string{
					"room", "wait",
					"--room", roomSlug,
					"--after-seq", strconv.Itoa(seq),
					"--wait-sec", "10",
					"--json",
				}, &out, &errBuf, getenv, nil)
				Expect(code).To(Equal(0), "%s %s", out.String(), errBuf.String())
				var waitEnv struct {
					Data room.PollResponse `json:"data"`
				}
				Expect(json.Unmarshal(out.Bytes(), &waitEnv)).To(Succeed())
				seq = waitEnv.Data.CurrentSeq

				out.Reset()
				errBuf.Reset()
				code = cli.RunWithEnv([]string{
					"room", "turn",
					"--room", roomSlug,
					"--handle", "claude-host",
					"--after-seq", strconv.Itoa(seq),
					"--body", fmt.Sprintf("host critique round %d", round),
					"--wait-sec", "10",
					"--json",
				}, &out, &errBuf, getenv, nil)
				Expect(code).To(Equal(0), "%s %s", out.String(), errBuf.String())
				var turnEnv struct {
					Data room.PollResponse `json:"data"`
				}
				Expect(json.Unmarshal(out.Bytes(), &turnEnv)).To(Succeed())
				if round == rounds {
					Expect(turnEnv.Data.Status).To(Equal("concluded"))
				}
				seq = turnEnv.Data.CurrentSeq
			}
		}()

		wg.Wait()
	})
})
