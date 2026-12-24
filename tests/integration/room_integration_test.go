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
	"strings"
	"sync"
	"testing"
	"time"

	"tether/internal/app"
	"tether/internal/cli"
	"tether/internal/daemon"
	"tether/internal/oauth"
	"tether/internal/room"
)

func startPairedTestDaemon(t *testing.T) (string, string, func(string) string, func()) {
	t.Helper()
	home := newShortHome(t)
	getenv := func(k string) string {
		if k == "TETHER_HOME" {
			return home
		}
		return ""
	}

	hooks, err := app.BuildDaemonHooks(home, cli.Version)
	if err != nil {
		t.Fatalf("BuildDaemonHooks: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runErrCh := make(chan error, 1)
	go func() {
		runErrCh <- daemon.Run(ctx, home, cli.Version, "127.0.0.1:0", hooks)
	}()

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
		cancel()
		t.Fatalf("daemon did not reach running state")
	}

	cleanup := func() {
		cancel()
		if err := <-runErrCh; err != nil {
			t.Errorf("daemon drain error: %v", err)
		}
	}

	baseURL := "http" + "://" + st.ListenAddr
	cbURI := "http" + "://127.0.0.1:59111/cb"
	var out, errBuf bytes.Buffer
	if code := cli.RunWithEnv([]string{"oauth", "init-client", "--redirect-uri", cbURI, "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		cleanup()
		t.Fatalf("oauth init-client failed: %s %s", out.String(), errBuf.String())
	}
	var initEnv struct {
		Data oauth.InitClientResult `json:"data"`
	}
	_ = json.Unmarshal(out.Bytes(), &initEnv)

	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"oauth", "pair", "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		cleanup()
		t.Fatalf("oauth pair failed: %s %s", out.String(), errBuf.String())
	}
	var pairEnv struct {
		Data oauth.PairWindowResult `json:"data"`
	}
	_ = json.Unmarshal(out.Bytes(), &pairEnv)

	verifier := "room_stress_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz"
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
	if err != nil {
		cleanup()
		t.Fatalf("authorize failed: %v", err)
	}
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
	if err != nil {
		cleanup()
		t.Fatalf("token failed: %v", err)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(tokResp.Body).Decode(&tok)
	_ = tokResp.Body.Close()

	return baseURL, tok.AccessToken, getenv, cleanup
}

func callMCPRoomTool(t *testing.T, baseURL, token, toolName string, args map[string]any) room.PollResponse {
	t.Helper()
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
	if err != nil {
		t.Fatalf("POST /mcp %s failed: %v", toolName, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var rpcResp struct {
		Result struct {
			IsError           bool              `json:"isError"`
			StructuredContent room.PollResponse `json:"structuredContent"`
		} `json:"result"`
	}
	raw, _ := json.Marshal(nil)
	_ = raw
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	if err := json.Unmarshal(buf.Bytes(), &rpcResp); err != nil {
		t.Fatalf("decode MCP response (%s): %v", buf.String(), err)
	}
	if rpcResp.Result.IsError {
		t.Fatalf("MCP tool %s returned isError=true: %s", toolName, buf.String())
	}
	return rpcResp.Result.StructuredContent
}

func TestConcurrentMCPUDSRoomDebateStress(t *testing.T) {
	baseURL, token, getenv, cleanup := startPairedTestDaemon(t)
	defer cleanup()

	const numRooms = 8
	const roundsPerRoom = 3 // 6 turns per room -> 48 concurrent MCP <-> UDS turns under -race

	var wg sync.WaitGroup
	errCh := make(chan error, numRooms*2)

	for r := 0; r < numRooms; r++ {
		roomSlug := fmt.Sprintf("stress-room-%d", r)
		wg.Add(2)

		// Goroutine A: Remote Gemini session speaking Streamable HTTP POST /mcp (`room_turn`).
		go func(slug string) {
			defer wg.Done()
			seq := 0
			for round := 1; round <= roundsPerRoom; round++ {
				res := callMCPRoomTool(t, baseURL, token, "room_turn", map[string]any{
					"room":       slug,
					"handle":     "gemini-remote",
					"body":       fmt.Sprintf("gemini proposal round %d", round),
					"after_seq":  seq,
					"max_rounds": roundsPerRoom,
					"wait_sec":   10,
				})
				for res.Status == "peer_thinking" {
					res = callMCPRoomTool(t, baseURL, token, "room_wait", map[string]any{
						"room":      slug,
						"after_seq": res.CurrentSeq,
						"wait_sec":  10,
					})
				}
				if round < roundsPerRoom && res.Status != "turn_received" {
					errCh <- fmt.Errorf("%s gemini round %d unexpected status %q (seq=%d)", slug, round, res.Status, res.CurrentSeq)
					return
				}
				if round == roundsPerRoom && res.Status != "concluded" {
					errCh <- fmt.Errorf("%s gemini final round expected concluded, got %q", slug, res.Status)
					return
				}
				seq = res.CurrentSeq
			}
		}(roomSlug)

		// Goroutine B: Host coding agent speaking `tether room wait|turn` over local 0600 UDS.
		go func(slug string) {
			defer wg.Done()
			seq := 0
			for round := 1; round <= roundsPerRoom; round++ {
				var out, errBuf bytes.Buffer
				code := cli.RunWithEnv([]string{
					"room", "wait",
					"--room", slug,
					"--after-seq", strconv.Itoa(seq),
					"--wait-sec", "10",
					"--json",
				}, &out, &errBuf, getenv, nil)
				if code != 0 {
					errCh <- fmt.Errorf("%s host wait round %d failed: %s %s", slug, round, out.String(), errBuf.String())
					return
				}
				var waitEnv struct {
					Data room.PollResponse `json:"data"`
				}
				if err := json.Unmarshal(out.Bytes(), &waitEnv); err != nil {
					errCh <- err
					return
				}
				seq = waitEnv.Data.CurrentSeq

				out.Reset()
				errBuf.Reset()
				code = cli.RunWithEnv([]string{
					"room", "turn",
					"--room", slug,
					"--handle", "claude-host",
					"--after-seq", strconv.Itoa(seq),
					"--body", fmt.Sprintf("host critique round %d", round),
					"--wait-sec", "10",
					"--json",
				}, &out, &errBuf, getenv, nil)
				if code != 0 {
					errCh <- fmt.Errorf("%s host turn round %d failed: %s %s", slug, round, out.String(), errBuf.String())
					return
				}
				var turnEnv struct {
					Data room.PollResponse `json:"data"`
				}
				if err := json.Unmarshal(out.Bytes(), &turnEnv); err != nil {
					errCh <- err
					return
				}
				if round == roundsPerRoom && turnEnv.Data.Status != "concluded" {
					errCh <- fmt.Errorf("%s host final round expected concluded, got %q", slug, turnEnv.Data.Status)
					return
				}
				seq = turnEnv.Data.CurrentSeq
			}
		}(roomSlug)
	}

	wg.Wait()
	close(errCh)
	var errs []string
	for e := range errCh {
		errs = append(errs, e.Error())
	}
	if len(errs) > 0 {
		t.Fatalf("concurrent MCP <-> UDS room stress errors:\n%s", strings.Join(errs, "\n"))
	}
}
