package app_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/app"
	"tether/internal/cli"
	"tether/internal/config"
	"tether/internal/mcp"
	"tether/internal/oauth"
	"tether/internal/room"
)

func TestApp(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal App Composition Suite")
}

func shortAppHome() string {
	base, err := os.MkdirTemp(config.ShortTempDir(), "tt-ap-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

func issueInMemoryToken(udsMux, httpMux *http.ServeMux) string {
	GinkgoHelper()
	cbURI := "http://127.0.0.1:59876/cb"
	initRec := httptest.NewRecorder()
	udsMux.ServeHTTP(initRec, httptest.NewRequest(http.MethodPost, "/v1/oauth/init-client", strings.NewReader(`{"redirect_uri":"`+cbURI+`"}`)))
	Expect(initRec.Code).To(Equal(http.StatusOK))
	var initEnv struct {
		Data oauth.InitClientResult `json:"data"`
	}
	Expect(json.Unmarshal(initRec.Body.Bytes(), &initEnv)).To(Succeed())

	pairRec := httptest.NewRecorder()
	udsMux.ServeHTTP(pairRec, httptest.NewRequest(http.MethodPost, "/v1/oauth/pair", strings.NewReader(`{"ttl_sec":300}`)))
	Expect(pairRec.Code).To(Equal(http.StatusOK))
	var pairEnv struct {
		Data oauth.PairWindowResult `json:"data"`
	}
	Expect(json.Unmarshal(pairRec.Body.Bytes(), &pairEnv)).To(Succeed())

	verifier := "app_test_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	authForm := url.Values{
		"response_type":         {"code"},
		"client_id":             {initEnv.Data.ClientID},
		"redirect_uri":          {cbURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"pairing_code":          {pairEnv.Data.PairingCode},
	}
	authReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(authForm.Encode()))
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	httpMux.ServeHTTP(authRec, authReq)
	Expect(authRec.Code).To(Equal(http.StatusFound))
	locURL, err := url.Parse(authRec.Header().Get("Location"))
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
	tokReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	httpMux.ServeHTTP(tokRec, tokReq)
	Expect(tokRec.Code).To(Equal(http.StatusOK))

	var tokResp struct {
		AccessToken string `json:"access_token"`
	}
	Expect(json.Unmarshal(tokRec.Body.Bytes(), &tokResp)).To(Succeed())
	Expect(tokResp.AccessToken).NotTo(BeEmpty())
	return tokResp.AccessToken
}

func listMCPTools(httpMux *http.ServeMux, token string) []mcp.ToolDefinition {
	GinkgoHelper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	httpMux.ServeHTTP(rec, req)
	Expect(rec.Code).To(Equal(http.StatusOK))
	var resp struct {
		Result struct {
			Tools []mcp.ToolDefinition `json:"tools"`
		} `json:"result"`
	}
	Expect(json.Unmarshal(rec.Body.Bytes(), &resp)).To(Succeed())
	return resp.Result.Tools
}

var _ = Describe("App composition root", func() {
	It("wires daemon hooks and the UDS room adapter in-memory", func() {
		home := shortAppHome()
		hooks, err := app.BuildDaemonHooks(home, cli.Version)
		Expect(err).NotTo(HaveOccurred())
		Expect(hooks.RegisterUDS).NotTo(BeNil())
		Expect(hooks.RegisterHTTP).NotTo(BeNil())

		udsMux := http.NewServeMux()
		hooks.RegisterUDS(udsMux)

		openRec := httptest.NewRecorder()
		udsMux.ServeHTTP(openRec, httptest.NewRequest(http.MethodPost, "/v1/room/open", strings.NewReader(`{"room":"unit-room","max_rounds":2,"topic":"clean-arch"}`)))
		Expect(openRec.Code).To(Equal(http.StatusOK))

		var env struct {
			OK   bool             `json:"ok"`
			Data room.RoomSummary `json:"data"`
		}
		Expect(json.Unmarshal(openRec.Body.Bytes(), &env)).To(Succeed())
		Expect(env.OK).To(BeTrue())
		Expect(env.Data.Room).To(Equal("unit-room"))
		Expect(env.Data.MaxTurns).To(Equal(4))

		var out, errBuf bytes.Buffer
		code := app.RunWithEnv([]string{"version"}, &out, &errBuf, func(string) string { return "" }, nil)
		Expect(code).To(Equal(0))
		Expect(out.String()).To(ContainSubstring("tether v0.1.1"))
	})

	It("wires Standalone (11-tool) and Aquarium (12-tool, incl. unmounted volume) profiles via BuildDaemonHooksWithEnv", func() {
		fakeUserHome := GinkgoT().TempDir()
		Expect(os.MkdirAll(filepath.Join(fakeUserHome, ".gemini", "config", "plugins", "aquarium"), 0o700)).To(Succeed())

		// 1. TETHER_IGNORE_LOCAL_CONFIG=1 + empty aquarium_plugin_root => Standalone (11 tools, aquarium_load -> -32602).
		standaloneHome := shortAppHome()
		stHooks, err := app.BuildDaemonHooksWithEnv(standaloneHome, cli.Version, func(k string) string {
			if k == "TETHER_IGNORE_LOCAL_CONFIG" {
				return "1"
			}
			return ""
		}, func() (string, error) {
			return fakeUserHome, nil
		})
		Expect(err).NotTo(HaveOccurred())
		stUDS := http.NewServeMux()
		stHTTP := http.NewServeMux()
		stHooks.RegisterUDS(stUDS)
		stHooks.RegisterHTTP(stHTTP)
		stToken := issueInMemoryToken(stUDS, stHTTP)
		stTools := listMCPTools(stHTTP, stToken)
		Expect(stTools).To(HaveLen(11))

		aqCall := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"aquarium_load","arguments":{"skill":"task-commit"}}}`))
		aqCall.Header.Set("Authorization", "Bearer "+stToken)
		aqRec := httptest.NewRecorder()
		stHTTP.ServeHTTP(aqRec, aqCall)
		Expect(aqRec.Code).To(Equal(http.StatusOK))
		Expect(aqRec.Body.String()).To(ContainSubstring("-32602"))

		// 2. Explicit non-existent (unmounted volume) aquarium_plugin_root in config.yaml => Aquarium (12 tools) even with TETHER_IGNORE_LOCAL_CONFIG=1.
		unmountedHome := shortAppHome()
		cfg := config.Default()
		cfg.AquariumPluginRoot = filepath.Join(unmountedHome, "unmounted-volume", "aquarium")
		Expect(config.EnsureHomeDirs(unmountedHome)).To(Succeed())
		Expect(config.WriteFileAtomic0600(config.ConfigPath(unmountedHome), []byte(cfg.FormatFlatYAML()))).To(Succeed())

		aqHooks, err := app.BuildDaemonHooksWithEnv(unmountedHome, cli.Version, func(k string) string {
			if k == "TETHER_IGNORE_LOCAL_CONFIG" {
				return "1"
			}
			return ""
		}, func() (string, error) {
			return "", os.ErrNotExist
		})
		Expect(err).NotTo(HaveOccurred())
		aqUDS := http.NewServeMux()
		aqHTTP := http.NewServeMux()
		aqHooks.RegisterUDS(aqUDS)
		aqHooks.RegisterHTTP(aqHTTP)
		aqToken := issueInMemoryToken(aqUDS, aqHTTP)
		aqTools := listMCPTools(aqHTTP, aqToken)
		Expect(aqTools).To(HaveLen(12))
	})
})
