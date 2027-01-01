package integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/app"
	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/mcp"
	"tether/internal/oauth"
)

var _ = Describe("OAuth 2.1 PKCE S256 and Streamable HTTP MCP over loopback and UDS", func() {
	It("completes local UDS pairing, PKCE S256 token issuance, 12-tool Aquarium /mcp discovery, and instant UDS revocation", func() {
		home := newShortHome()
		cfg := config.Default()
		cfg.AquariumPluginRoot = filepath.Join(home, "aquarium-plugin")
		Expect(config.EnsureHomeDirs(home)).To(Succeed())
		Expect(config.WriteFileAtomic0600(config.ConfigPath(home), []byte(cfg.FormatFlatYAML()))).To(Succeed())

		getenv := func(k string) string {
			switch k {
			case "TETHER_HOME":
				return home
			case "TETHER_IGNORE_LOCAL_CONFIG":
				return "1"
			default:
				return ""
			}
		}

		hooks, err := app.BuildDaemonHooksWithEnv(home, cli.Version, getenv, nil)
		Expect(err).NotTo(HaveOccurred())

		readyCh := make(chan daemon.StatusInfo, 1)
		hooks.OnReady = func(st daemon.StatusInfo) {
			readyCh <- st
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		runErrCh := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			runErrCh <- daemon.Run(ctx, home, cli.Version, "127.0.0.1:0", hooks)
		}()

		var st daemon.StatusInfo
		select {
		case st = <-readyCh:
		case err := <-runErrCh:
			Fail("daemon failed before ready: " + err.Error())
		case <-time.After(5 * time.Second):
			Fail("daemon failed to reach running state")
		}
		defer func() {
			cancel()
			Expect(<-runErrCh).NotTo(HaveOccurred())
		}()

		baseURL := "http" + "://" + st.ListenAddr
		noRedirectClient := &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}

		mcpUnauth, err := http.Post(baseURL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		Expect(err).NotTo(HaveOccurred())
		_ = mcpUnauth.Body.Close()
		Expect(mcpUnauth.StatusCode).To(Equal(http.StatusUnauthorized))

		authClosed, err := http.Get(baseURL + "/oauth/authorize?response_type=code")
		Expect(err).NotTo(HaveOccurred())
		_ = authClosed.Body.Close()
		Expect(authClosed.StatusCode).To(Equal(http.StatusForbidden))

		cbURI := "http" + "://127.0.0.1:59999/cb"
		var out, errBuf bytes.Buffer
		Expect(cli.RunWithEnv([]string{"oauth", "init-client", "--redirect-uri", cbURI, "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		var initEnv struct {
			Data oauth.InitClientResult `json:"data"`
		}
		Expect(json.Unmarshal(out.Bytes(), &initEnv)).To(Succeed())

		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"oauth", "pair", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		var pairEnv struct {
			Data oauth.PairWindowResult `json:"data"`
		}
		Expect(json.Unmarshal(out.Bytes(), &pairEnv)).To(Succeed())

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
		Expect(err).NotTo(HaveOccurred())
		_ = authResp.Body.Close()
		Expect(authResp.StatusCode).To(Equal(http.StatusFound))
		locURL, err := url.Parse(authResp.Header.Get("Location"))
		Expect(err).NotTo(HaveOccurred())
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
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = tokResp.Body.Close() }()
		Expect(tokResp.StatusCode).To(Equal(http.StatusOK))
		var tokens struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		}
		Expect(json.NewDecoder(tokResp.Body).Decode(&tokens)).To(Succeed())

		initReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":9,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"int-test","version":"1.0"}}}`))
		initReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		initReq.Header.Set("Content-Type", "application/json")
		initReq.Header.Set("MCP-Protocol-Version", mcp.Protocol20251125)
		initResp, err := http.DefaultClient.Do(initReq)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = initResp.Body.Close() }()
		Expect(initResp.StatusCode).To(Equal(http.StatusOK))
		var initRPC struct {
			Result struct {
				ServerInfo struct {
					Title string `json:"title"`
				} `json:"serverInfo"`
				Instructions string `json:"instructions"`
			} `json:"result"`
		}
		wantAqProf := mcp.ResolveHostProfile(runtime.GOOS, cfg.AquariumPluginRoot, getenv, nil)
		osKeyword := "macOS"
		if runtime.GOOS == "windows" {
			osKeyword = "Windows"
		}
		Expect(json.NewDecoder(initResp.Body).Decode(&initRPC)).To(Succeed())
		Expect(initRPC.Result.ServerInfo.Title).To(Equal(mcp.ServerTitleForProfile(wantAqProf)))
		Expect(utf8.RuneCountInString(initRPC.Result.Instructions)).To(BeNumerically(">", 0))
		Expect(utf8.RuneCountInString(initRPC.Result.Instructions)).To(BeNumerically("<=", mcp.MaxServerInstructionsChars))
		for _, kw := range []string{
			"Tether", osKeyword, "commits", "tests", "Herdr", "Aquarium",
			"Sorage", "architect", "Rendezvous", "gaori", "mulgae", "tide", "seachart",
			"sanho", "podway", "airlock", "gul",
		} {
			Expect(initRPC.Result.Instructions).To(ContainSubstring(kw))
		}

		mcpReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":10,"method":"tools/list"}`))
		mcpReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		mcpReq.Header.Set("Content-Type", "application/json")
		mcpReq.Header.Set("MCP-Protocol-Version", mcp.Protocol20251125)
		mcpResp, err := http.DefaultClient.Do(mcpReq)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = mcpResp.Body.Close() }()
		Expect(mcpResp.StatusCode).To(Equal(http.StatusOK))
		rawListBody, err := io.ReadAll(mcpResp.Body)
		Expect(err).NotTo(HaveOccurred())
		Expect(len(rawListBody)).To(BeNumerically("<=", mcp.MaxToolsListBytes))
		var listRPC struct {
			Result struct {
				Tools []mcp.ToolDefinition `json:"tools"`
			} `json:"result"`
		}
		Expect(json.Unmarshal(rawListBody, &listRPC)).To(Succeed())
		Expect(listRPC.Result.Tools).To(HaveLen(12))
		wantKeywords := map[string][]string{
			"workspace_list": {"Tether:", "sync", osKeyword, "architect", "Sorage"},
			"fs_read":        {"Tether:", "roadmap", "dossier", "specs"},
			"fs_edit":        {"Tether:", "update", "roadmap", "dossier"},
			"term_exec":      {"Tether:", "commit", "push", "sorage", "gaori", "mulgae", "tide", "seachart", "sanho", "podway", "airlock", "gul", "task-commit"},
			"herdr_open":     {"Tether:", "reviewer/worker", "agy", "claude", "codex", "zcode"},
			"aquarium_load":  {"Tether:", "Aquarium", "SKILL markdown", "herdr-review-repeat", "release-handler", "tool-adoption", "task-commit"},
			"room_turn":      {"Tether:", "Rendezvous", "25s"},
		}
		for _, tool := range listRPC.Result.Tools {
			Expect(tool.Title).NotTo(BeEmpty())
			Expect(tool.Title).To(Equal(tool.Annotations.Title))
			Expect(strings.TrimSuffix(tool.Description, ".")).NotTo(ContainSubstring("."))
			for _, kw := range wantKeywords[tool.Name] {
				Expect(tool.Description).To(ContainSubstring(kw), "tool %s missing keyword %q", tool.Name, kw)
			}
		}

		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"oauth", "revoke", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		mcpAfterRevoke, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":11,"method":"ping"}`))
		mcpAfterRevoke.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		revResp, err := http.DefaultClient.Do(mcpAfterRevoke)
		Expect(err).NotTo(HaveOccurred())
		_ = revResp.Body.Close()
		Expect(revResp.StatusCode).To(Equal(http.StatusUnauthorized))
	})

	It("publishes the 11-tool Standalone /mcp profile and rejects aquarium_load with -32602 when aquarium_plugin_root is empty and TETHER_IGNORE_LOCAL_CONFIG=1", func() {
		home := newShortHome()
		getenv := func(k string) string {
			switch k {
			case "TETHER_HOME":
				return home
			case "TETHER_IGNORE_LOCAL_CONFIG":
				return "1"
			default:
				return ""
			}
		}

		hooks, err := app.BuildDaemonHooksWithEnv(home, cli.Version, getenv, nil)
		Expect(err).NotTo(HaveOccurred())

		readyCh := make(chan daemon.StatusInfo, 1)
		hooks.OnReady = func(st daemon.StatusInfo) {
			readyCh <- st
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		runErrCh := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			runErrCh <- daemon.Run(ctx, home, cli.Version, "127.0.0.1:0", hooks)
		}()

		var st daemon.StatusInfo
		select {
		case st = <-readyCh:
		case err := <-runErrCh:
			Fail("daemon failed before ready: " + err.Error())
		case <-time.After(5 * time.Second):
			Fail("daemon failed to reach running state")
		}
		defer func() {
			cancel()
			Expect(<-runErrCh).NotTo(HaveOccurred())
		}()

		baseURL := "http" + "://" + st.ListenAddr
		noRedirectClient := &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}

		cbURI := "http" + "://127.0.0.1:59998/cb"
		var out, errBuf bytes.Buffer
		Expect(cli.RunWithEnv([]string{"oauth", "init-client", "--redirect-uri", cbURI, "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		var initEnv struct {
			Data oauth.InitClientResult `json:"data"`
		}
		Expect(json.Unmarshal(out.Bytes(), &initEnv)).To(Succeed())

		out.Reset()
		errBuf.Reset()
		Expect(cli.RunWithEnv([]string{"oauth", "pair", "--json"}, &out, &errBuf, getenv, nil)).To(Equal(0))
		var pairEnv struct {
			Data oauth.PairWindowResult `json:"data"`
		}
		Expect(json.Unmarshal(out.Bytes(), &pairEnv)).To(Succeed())

		verifier := "standalone_int_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz"
		sum := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(sum[:])

		authForm := url.Values{
			"response_type":         {"code"},
			"client_id":             {initEnv.Data.ClientID},
			"redirect_uri":          {cbURI},
			"code_challenge":        {challenge},
			"code_challenge_method": {"S256"},
			"state":                 {"standalone-state"},
			"pairing_code":          {pairEnv.Data.PairingCode},
		}
		authResp, err := noRedirectClient.PostForm(baseURL+"/oauth/authorize", authForm)
		Expect(err).NotTo(HaveOccurred())
		_ = authResp.Body.Close()
		Expect(authResp.StatusCode).To(Equal(http.StatusFound))
		locURL, err := url.Parse(authResp.Header.Get("Location"))
		Expect(err).NotTo(HaveOccurred())

		tokForm := url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {locURL.Query().Get("code")},
			"redirect_uri":  {cbURI},
			"client_id":     {initEnv.Data.ClientID},
			"client_secret": {initEnv.Data.ClientSecret},
			"code_verifier": {verifier},
		}
		tokResp, err := http.PostForm(baseURL+"/oauth/token", tokForm)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = tokResp.Body.Close() }()
		Expect(tokResp.StatusCode).To(Equal(http.StatusOK))
		var tokens struct {
			AccessToken string `json:"access_token"`
		}
		Expect(json.NewDecoder(tokResp.Body).Decode(&tokens)).To(Succeed())

		wantProf := mcp.ResolveHostProfile(runtime.GOOS, "", getenv, nil)
		Expect(wantProf.Mode).To(Equal(mcp.ProfileStandalone))

		initReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"int-standalone","version":"1.0"}}}`))
		initReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		initReq.Header.Set("Content-Type", "application/json")
		initResp, err := http.DefaultClient.Do(initReq)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = initResp.Body.Close() }()
		Expect(initResp.StatusCode).To(Equal(http.StatusOK))
		var initRPC struct {
			Result struct {
				ServerInfo struct {
					Title string `json:"title"`
				} `json:"serverInfo"`
				Instructions string `json:"instructions"`
			} `json:"result"`
		}
		Expect(json.NewDecoder(initResp.Body).Decode(&initRPC)).To(Succeed())
		Expect(initRPC.Result.ServerInfo.Title).To(Equal(mcp.ServerTitleForProfile(wantProf)))
		Expect(initRPC.Result.Instructions).To(Equal(mcp.ServerInstructionsForProfile(wantProf)))
		Expect(utf8.RuneCountInString(initRPC.Result.Instructions)).To(BeNumerically("<=", mcp.MaxServerInstructionsChars))

		listReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
		listReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		listReq.Header.Set("Content-Type", "application/json")
		listResp, err := http.DefaultClient.Do(listReq)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = listResp.Body.Close() }()
		rawList, err := io.ReadAll(listResp.Body)
		Expect(err).NotTo(HaveOccurred())
		Expect(len(rawList)).To(BeNumerically("<=", mcp.MaxToolsListBytes))

		var listRPC struct {
			Result struct {
				Tools []mcp.ToolDefinition `json:"tools"`
			} `json:"result"`
		}
		Expect(json.Unmarshal(rawList, &listRPC)).To(Succeed())
		Expect(listRPC.Result.Tools).To(HaveLen(11))
		for _, tool := range listRPC.Result.Tools {
			Expect(tool.Name).NotTo(Equal("aquarium_load"))
		}

		aqReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"aquarium_load","arguments":{"skill":"task-commit"}}}`))
		aqReq.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		aqReq.Header.Set("Content-Type", "application/json")
		aqResp, err := http.DefaultClient.Do(aqReq)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = aqResp.Body.Close() }()
		aqBody, err := io.ReadAll(aqResp.Body)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(aqBody)).To(ContainSubstring("-32602"))
	})
})
