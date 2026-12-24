package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"tether/internal/app"
	"tether/internal/cli"
	"tether/internal/daemon"
	"tether/internal/mcp"
	"tether/internal/oauth"
)

func TestOAuth21PKCEAndStreamableHTTPMCPEndToEndOverLoopbackAndUDS(t *testing.T) {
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
	defer cancel()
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
		t.Fatalf("daemon failed to reach running state")
	}
	defer func() {
		cancel()
		if drainErr := <-runErrCh; drainErr != nil {
			t.Errorf("daemon drain error: %v", drainErr)
		}
	}()

	baseURL := "http" + "://" + st.ListenAddr
	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. Unauthenticated POST /mcp returns 401.
	mcpUnauth, err := http.Post(baseURL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	if err != nil {
		t.Fatalf("POST /mcp unauth: %v", err)
	}
	_ = mcpUnauth.Body.Close()
	if mcpUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /mcp, got %d", mcpUnauth.StatusCode)
	}

	// 2. Closed-by-default /oauth/authorize returns 403 before local `tether oauth pair`.
	authClosed, err := http.Get(baseURL + "/oauth/authorize?response_type=code")
	if err != nil {
		t.Fatalf("GET /oauth/authorize: %v", err)
	}
	_ = authClosed.Body.Close()
	if authClosed.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 PAIRING_WINDOW_CLOSED, got %d", authClosed.StatusCode)
	}

	// 3. Run `tether oauth init-client` and `tether oauth pair` over local UDS via CLI.
	cbURI := "http" + "://127.0.0.1:59999/cb"
	var out, errBuf bytes.Buffer
	if code := cli.RunWithEnv([]string{"oauth", "init-client", "--redirect-uri", cbURI, "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("oauth init-client failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	var initEnv struct {
		Data oauth.InitClientResult `json:"data"`
	}
	if err := json.Unmarshal(out.Bytes(), &initEnv); err != nil {
		t.Fatalf("decode init-client: %v", err)
	}

	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"oauth", "pair", "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("oauth pair failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	var pairEnv struct {
		Data oauth.PairWindowResult `json:"data"`
	}
	if err := json.Unmarshal(out.Bytes(), &pairEnv); err != nil {
		t.Fatalf("decode pair: %v", err)
	}

	// 4. Complete PKCE S256 authorization + token exchange.
	verifier := "v9s8d7f6g5h4j3k2l1m0n9b8v7c6x5z4a3s2d1f0g9h8j7k6l5_pkce_test"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	authForm := url.Values{
		"response_type":         {"code"},
		"client_id":             {initEnv.Data.ClientID},
		"redirect_uri":          {cbURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"int-state"},
		"pairing_code":          {pairEnv.Data.PairingCode},
	}
	authResp, err := noRedirectClient.PostForm(baseURL+"/oauth/authorize", authForm)
	if err != nil {
		t.Fatalf("POST /oauth/authorize: %v", err)
	}
	_ = authResp.Body.Close()
	if authResp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 from /oauth/authorize, got %d", authResp.StatusCode)
	}
	locURL, err := url.Parse(authResp.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	authCode := locURL.Query().Get("code")

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {authCode},
		"redirect_uri":  {cbURI},
		"client_id":     {initEnv.Data.ClientID},
		"client_secret": {initEnv.Data.ClientSecret},
		"code_verifier": {verifier},
	}
	tokResp, err := http.PostForm(baseURL+"/oauth/token", tokForm)
	if err != nil {
		t.Fatalf("POST /oauth/token: %v", err)
	}
	defer func() { _ = tokResp.Body.Close() }()
	if tokResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /oauth/token, got %d", tokResp.StatusCode)
	}
	var tokens struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(tokResp.Body).Decode(&tokens); err != nil {
		t.Fatalf("decode tokens: %v", err)
	}

	// 5. Call POST /mcp tools/list with Bearer token and assert exact 12 tools.
	mcpReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":10,"method":"tools/list"}`))
	mcpReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("MCP-Protocol-Version", mcp.Protocol20251125)
	mcpResp, err := http.DefaultClient.Do(mcpReq)
	if err != nil {
		t.Fatalf("POST /mcp tools/list: %v", err)
	}
	defer func() { _ = mcpResp.Body.Close() }()
	if mcpResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on authenticated /mcp, got %d", mcpResp.StatusCode)
	}
	var listRPC struct {
		Result struct {
			Tools []mcp.ToolDefinition `json:"tools"`
		} `json:"result"`
	}
	if err := json.NewDecoder(mcpResp.Body).Decode(&listRPC); err != nil {
		t.Fatalf("decode tools/list response: %v", err)
	}
	if len(listRPC.Result.Tools) != 12 {
		t.Fatalf("expected 12 tools over live /mcp, got %d", len(listRPC.Result.Tools))
	}

	// 6. Revoke via CLI over UDS and verify /mcp immediately returns 401.
	out.Reset()
	errBuf.Reset()
	if code := cli.RunWithEnv([]string{"oauth", "revoke", "--json"}, &out, &errBuf, getenv, nil); code != 0 {
		t.Fatalf("oauth revoke failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	mcpAfterRevoke, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":11,"method":"ping"}`))
	mcpAfterRevoke.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	revResp, err := http.DefaultClient.Do(mcpAfterRevoke)
	if err != nil {
		t.Fatalf("POST /mcp after revoke: %v", err)
	}
	_ = revResp.Body.Close()
	if revResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 immediately after `tether oauth revoke`, got %d", revResp.StatusCode)
	}
}
