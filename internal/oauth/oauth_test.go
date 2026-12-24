package oauth_test

import (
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
	"time"

	"tether/internal/config"
	"tether/internal/oauth"
)

func shortOAuthHome(t *testing.T) string {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "tt-oa-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestClosedByDefaultPairingLeasePKCES256StableRefreshAndRevoke(t *testing.T) {
	t.Parallel()

	home := shortOAuthHome(t)
	now := time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	prov := oauth.NewProvider(home, clock)
	mux := http.NewServeMux()
	prov.RegisterHTTP(mux)

	// 1. Metadata endpoint omits registration_endpoint (no open DCR) and advertises S256.
	metaRec := httptest.NewRecorder()
	mux.ServeHTTP(metaRec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if metaRec.Code != http.StatusOK {
		t.Fatalf("metadata expected 200, got %d", metaRec.Code)
	}
	var meta map[string]any
	if err := json.Unmarshal(metaRec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("unmarshal metadata: %v", err)
	}
	if _, hasDCR := meta["registration_endpoint"]; hasDCR {
		t.Fatalf("metadata must omit registration_endpoint")
	}

	// 2. Closed by default: /oauth/authorize returns 403 PAIRING_WINDOW_CLOSED before `tether oauth pair`.
	closedRec := httptest.NewRecorder()
	mux.ServeHTTP(closedRec, httptest.NewRequest(http.MethodGet, "/oauth/authorize?response_type=code", nil))
	if closedRec.Code != http.StatusForbidden || !strings.Contains(closedRec.Body.String(), "PAIRING_WINDOW_CLOSED") {
		t.Fatalf("expected 403 PAIRING_WINDOW_CLOSED, got %d %s", closedRec.Code, closedRec.Body.String())
	}

	// 3. Initialize single-owner static client (using loopback callback URI).
	cbURI := "http" + "://127.0.0.1:55123/oauth/callback"
	initRes, err := prov.InitClient(cbURI)
	if err != nil {
		t.Fatalf("InitClient failed: %v", err)
	}
	clientFileBytes, err := os.ReadFile(config.OAuthClientPath(home))
	if err != nil {
		t.Fatalf("read client.json: %v", err)
	}
	if strings.Contains(string(clientFileBytes), initRes.ClientSecret) {
		t.Fatalf("client.json must never store plaintext client_secret")
	}

	// 4. Open 5-minute pairing window and verify expiry via injected Clock (zero time.Sleep).
	pair1, err := prov.OpenPairingWindow(300)
	if err != nil {
		t.Fatalf("OpenPairingWindow: %v", err)
	}
	if len(strings.Split(pair1.PairingCode, "-")) != 8 {
		t.Fatalf("expected 8-group pairing code, got %q", pair1.PairingCode)
	}

	// Advance clock by 301s -> window expires automatically and returns 403 PAIRING_WINDOW_CLOSED.
	now = now.Add(301 * time.Second)
	expRec := httptest.NewRecorder()
	mux.ServeHTTP(expRec, httptest.NewRequest(http.MethodGet, "/oauth/authorize?response_type=code", nil))
	if expRec.Code != http.StatusForbidden || !strings.Contains(expRec.Body.String(), "PAIRING_WINDOW_CLOSED") {
		t.Fatalf("expected expired pairing lease to return 403, got %d %s", expRec.Code, expRec.Body.String())
	}

	// 5. Re-open pairing window, submit valid PKCE S256 + pairing code, and verify window is immediately consumed.
	pair2, err := prov.OpenPairingWindow(300)
	if err != nil {
		t.Fatalf("OpenPairingWindow 2: %v", err)
	}
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk_tether_pkce_verifier"
	challenge := pkceChallenge(verifier)

	form := url.Values{
		"response_type":         {"code"},
		"client_id":             {initRes.ClientID},
		"redirect_uri":          {cbURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"xyz-state-123"},
		"pairing_code":          {pair2.PairingCode},
	}
	authReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(form.Encode()))
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	mux.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect on valid pairing, got %d (%s)", authRec.Code, authRec.Body.String())
	}

	loc, err := url.Parse(authRec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect Location: %v", err)
	}
	if loc.Query().Get("state") != "xyz-state-123" {
		t.Fatalf("state mismatch: %s", loc.String())
	}
	authCode := loc.Query().Get("code")
	if authCode == "" {
		t.Fatalf("missing authorization code in redirect")
	}

	// Replay of pairing code immediately fails with 403 PAIRING_WINDOW_CLOSED because window was single-use consumed.
	replayPairRec := httptest.NewRecorder()
	replayReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(form.Encode()))
	replayReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mux.ServeHTTP(replayPairRec, replayReq)
	if replayPairRec.Code != http.StatusForbidden {
		t.Fatalf("expected pairing window consumed after first code issue, got %d", replayPairRec.Code)
	}

	// 6. Exchange authorization code for access_token + persistent refresh_token.
	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {authCode},
		"redirect_uri":  {cbURI},
		"client_id":     {initRes.ClientID},
		"client_secret": {initRes.ClientSecret},
		"code_verifier": {verifier},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	mux.ServeHTTP(tokRec, tokReq)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("token exchange failed: %d %s", tokRec.Code, tokRec.Body.String())
	}

	var tokResp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &tokResp); err != nil {
		t.Fatalf("unmarshal token response: %v", err)
	}
	if !prov.VerifyBearerToken("Bearer " + tokResp.AccessToken) {
		t.Fatalf("VerifyBearerToken rejected freshly issued access token")
	}

	// Replaying single-use authCode fails with 400 invalid_grant.
	tokReplay := httptest.NewRecorder()
	tokReplayReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
	tokReplayReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	mux.ServeHTTP(tokReplay, tokReplayReq)
	if tokReplay.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on single-use auth code replay, got %d", tokReplay.Code)
	}

	// 7. Advance clock past access_token 3600s TTL -> Bearer fails, then refresh_token issues new access_token WITHOUT rotating refresh_token!
	now = now.Add(3601 * time.Second)
	if prov.VerifyBearerToken("Bearer " + tokResp.AccessToken) {
		t.Fatalf("expired access token must be rejected")
	}

	for round := 0; round < 2; round++ {
		refForm := url.Values{
			"grant_type":    {"refresh_token"},
			"refresh_token": {tokResp.RefreshToken},
		}
		refReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(refForm.Encode()))
		refReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		refReq.SetBasicAuth(initRes.ClientID, initRes.ClientSecret)
		refRec := httptest.NewRecorder()
		mux.ServeHTTP(refRec, refReq)
		if refRec.Code != http.StatusOK {
			t.Fatalf("refresh round %d failed: %d %s", round, refRec.Code, refRec.Body.String())
		}
		var refreshed struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		}
		if err := json.Unmarshal(refRec.Body.Bytes(), &refreshed); err != nil {
			t.Fatalf("unmarshal refresh: %v", err)
		}
		if refreshed.RefreshToken != tokResp.RefreshToken {
			t.Fatalf("refresh_token must remain stable without rotation: got %q, want %q", refreshed.RefreshToken, tokResp.RefreshToken)
		}
		if !prov.VerifyBearerToken("Bearer " + refreshed.AccessToken) {
			t.Fatalf("VerifyBearerToken rejected refreshed access token")
		}
		tokResp.AccessToken = refreshed.AccessToken
	}

	// 8. Instant revocation invalidates both access_token and refresh_token immediately (401 invalid_token).
	if _, err := prov.Revoke(); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if prov.VerifyBearerToken("Bearer " + tokResp.AccessToken) {
		t.Fatalf("revoked access token must fail VerifyBearerToken")
	}
	revRefForm := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tokResp.RefreshToken},
		"client_id":     {initRes.ClientID},
		"client_secret": {initRes.ClientSecret},
	}
	revRefReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(revRefForm.Encode()))
	revRefReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	revRefRec := httptest.NewRecorder()
	mux.ServeHTTP(revRefRec, revRefReq)
	if revRefRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 invalid_token after revoke, got %d (%s)", revRefRec.Code, revRefRec.Body.String())
	}

	// 9. Verify audit.jsonl has mode 0600 and contains zero raw secrets/tokens.
	auditPath := config.AuditLogPath(home)
	auditInfo, err := os.Lstat(auditPath)
	if err != nil || auditInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 audit.jsonl, got %v (err=%v)", auditInfo, err)
	}
	auditRaw, err := os.ReadFile(auditPath)
	if err != nil {
		t.Fatalf("read audit.jsonl: %v", err)
	}
	for _, secret := range []string{initRes.ClientSecret, pair2.PairingCode, authCode, tokResp.AccessToken, tokResp.RefreshToken, verifier} {
		if secret != "" && strings.Contains(string(auditRaw), secret) {
			t.Fatalf("audit.jsonl leaked sensitive secret %q", secret)
		}
	}
}

func TestClientStoreStatCacheAndOfflineRevokeInvalidation(t *testing.T) {
	t.Parallel()

	home := shortOAuthHome(t)
	now := time.Date(2026, 12, 24, 7, 0, 0, 0, time.UTC)
	prov := oauth.NewProvider(home, func() time.Time { return now })
	mux := http.NewServeMux()
	prov.RegisterHTTP(mux)

	cbURI := "http" + "://127.0.0.1:55124/cb"
	initRes, err := prov.InitClient(cbURI)
	if err != nil {
		t.Fatalf("InitClient: %v", err)
	}
	pair, err := prov.OpenPairingWindow(300)
	if err != nil {
		t.Fatalf("OpenPairingWindow: %v", err)
	}
	verifier := "stat_cache_pkce_verifier_0123456789_abcdefghijklmnopqrstuvwxyz"
	authForm := url.Values{
		"response_type":         {"code"},
		"client_id":             {initRes.ClientID},
		"redirect_uri":          {cbURI},
		"code_challenge":        {pkceChallenge(verifier)},
		"code_challenge_method": {"S256"},
		"pairing_code":          {pair.PairingCode},
	}
	authReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(authForm.Encode()))
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	mux.ServeHTTP(authRec, authReq)
	loc, _ := url.Parse(authRec.Header().Get("Location"))

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {loc.Query().Get("code")},
		"redirect_uri":  {cbURI},
		"client_id":     {initRes.ClientID},
		"client_secret": {initRes.ClientSecret},
		"code_verifier": {verifier},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	mux.ServeHTTP(tokRec, tokReq)

	var tok struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tok)

	// Repeated hot-path verifications hit ClientStore's stat-validated in-memory cache.
	for i := 0; i < 8; i++ {
		if !prov.VerifyBearerToken("Bearer " + tok.AccessToken) {
			t.Fatalf("VerifyBearerToken iteration %d failed", i)
		}
	}

	// External disk-level revocation alters client.json size/mtime and invalidates the cached snapshot on next check.
	if _, err := oauth.RevokeTokensFile(home, now.Add(time.Second)); err != nil {
		t.Fatalf("RevokeTokensFile: %v", err)
	}
	if prov.VerifyBearerToken("Bearer " + tok.AccessToken) {
		t.Fatalf("expected stat-cached ClientStore to detect external RevokeTokensFile update immediately")
	}
}
