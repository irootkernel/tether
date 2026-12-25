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

func TestPasswordComplexity10MinPersistentWindowAndWebCryptoChallengeProof(t *testing.T) {
	t.Parallel()

	// 1. Strict 12-char + uppercase + lowercase + digit + special policy enforcement.
	for _, weak := range []string{
		"Ab1!short",         // < 12 chars
		"lowercase123!@#",   // missing uppercase
		"UPPERCASE123!@#",   // missing lowercase
		"NoDigitsHere!@#",   // missing digit
		"NoSpecialChar123",  // missing special character
		"BadControl\x071A!", // control char
	} {
		if err := oauth.ValidatePairingPassword(weak); err == nil {
			t.Fatalf("weak password %q unexpectedly passed validation", weak)
		}
	}
	validPw := "Tether#2026!Secure"
	if err := oauth.ValidatePairingPassword(validPw); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}

	home := shortOAuthHome(t)
	now := time.Date(2026, 12, 25, 3, 20, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	pwRec, err := oauth.SavePairingPassword(home, validPw, now)
	if err != nil {
		t.Fatalf("SavePairingPassword failed: %v", err)
	}
	pwDisk, err := os.ReadFile(config.OAuthPasswordPath(home))
	if err != nil || strings.Contains(string(pwDisk), validPw) {
		t.Fatalf("password.json must never contain plaintext password")
	}

	prov1 := oauth.NewProvider(home, clock)
	cbURI := "http" + "://127.0.0.1:55125/cb"
	initRes, err := prov1.InitClient(cbURI)
	if err != nil {
		t.Fatalf("InitClient: %v", err)
	}

	// 2. Default pairing window is 600s (10m), AuthMode is "password", and survives daemon restart (NewProvider)!
	pairRes, err := prov1.OpenPairingWindow(0)
	if err != nil {
		t.Fatalf("OpenPairingWindow default failed: %v", err)
	}
	if pairRes.TTLSeconds != 600 || pairRes.AuthMode != "password" || pairRes.PairingCode != "" {
		t.Fatalf("expected 600s password-mode pairing window, got %#v", pairRes)
	}

	// Advance 420s (7 minutes — past old 5m limit, inside new 10m limit!) AND simulate daemon restart with prov2!
	now = now.Add(420 * time.Second)
	prov2 := oauth.NewProvider(home, clock)
	mux := http.NewServeMux()
	prov2.RegisterHTTP(mux)

	verifier := "webcrypto_challenge_pkce_verifier_0123456789_abcdefghijklmnop"
	challenge := pkceChallenge(verifier)

	// 3. GET /oauth/authorize renders WebCrypto challenge form with CSP connect-src 'self' and WITHOUT form-action 'self'
	// (which would otherwise block 302 external callback redirects in Chromium/WebKit).
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {initRes.ClientID},
		"redirect_uri":          {cbURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"wc-state"},
	}
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+q.Encode(), nil))
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), "PBKDF2") {
		t.Fatalf("expected 200 WebCrypto password form after 7m + restart, got %d %s", getRec.Code, getRec.Body.String())
	}
	csp := getRec.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "form-action") || !strings.Contains(csp, "connect-src 'self'") {
		t.Fatalf("expected CSP to omit form-action and include connect-src 'self', got %q", csp)
	}

	bodyHTML := getRec.Body.String()
	nonceMarker := `name="challenge_nonce" value="`
	nIdx := strings.Index(bodyHTML, nonceMarker)
	if nIdx < 0 {
		t.Fatalf("missing challenge_nonce hidden field in HTML")
	}
	rest := bodyHTML[nIdx+len(nonceMarker):]
	challengeNonce := rest[:strings.IndexByte(rest, '"')]

	// 4. Browser fetch() flow (`Accept: application/json`): wrong password returns 403 JSON with retry=true + fresh challenge_nonce.
	wrongSalt, _ := base64.StdEncoding.DecodeString(pwRec.SaltB64)
	wrongDK := oauth.DerivePBKDF2SHA256("Wrong#2026!Pass99", wrongSalt, pwRec.Iterations)
	wrongProof := oauth.ComputeChallengeProof(wrongDK, challengeNonce, initRes.ClientID, challenge)

	badForm := url.Values{
		"response_type":         {"code"},
		"client_id":             {initRes.ClientID},
		"redirect_uri":          {cbURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"wc-state"},
		"challenge_nonce":       {challengeNonce},
		"pairing_proof":         {wrongProof},
	}
	badReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(badForm.Encode()))
	badReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badReq.Header.Set("Accept", "application/json")
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 retry JSON on wrong password, got %d %s", badRec.Code, badRec.Body.String())
	}
	var retryPayload struct {
		Retry          bool   `json:"retry"`
		ErrorMessage   string `json:"error_message"`
		ChallengeNonce string `json:"challenge_nonce"`
	}
	if err := json.Unmarshal(badRec.Body.Bytes(), &retryPayload); err != nil {
		t.Fatalf("unmarshal retry JSON: %v (%s)", err, badRec.Body.String())
	}
	if !retryPayload.Retry || retryPayload.ChallengeNonce == "" || retryPayload.ChallengeNonce == challengeNonce {
		t.Fatalf("expected retry=true with fresh single-use challenge_nonce, got %#v", retryPayload)
	}

	// 5. Browser fetch() flow (`Accept: application/json`): valid WebCrypto proof returns 200 JSON `{ok: true, redirect_to: ...}`
	// so window.location.replace() navigates cleanly without CSP form-action redirect blocking.
	rightDK := oauth.DerivePBKDF2SHA256(validPw, wrongSalt, pwRec.Iterations)
	validProof := oauth.ComputeChallengeProof(rightDK, retryPayload.ChallengeNonce, initRes.ClientID, challenge)

	goodForm := url.Values{
		"response_type":         {"code"},
		"client_id":             {initRes.ClientID},
		"redirect_uri":          {cbURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"wc-state"},
		"challenge_nonce":       {retryPayload.ChallengeNonce},
		"pairing_proof":         {validProof},
	}
	goodReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(goodForm.Encode()))
	goodReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	goodReq.Header.Set("Accept", "application/json")
	goodRec := httptest.NewRecorder()
	mux.ServeHTTP(goodRec, goodReq)
	if goodRec.Code != http.StatusOK {
		t.Fatalf("expected 200 JSON redirect_to on valid WebCrypto proof, got %d (%s)", goodRec.Code, goodRec.Body.String())
	}
	var okPayload struct {
		OK         bool   `json:"ok"`
		RedirectTo string `json:"redirect_to"`
	}
	if err := json.Unmarshal(goodRec.Body.Bytes(), &okPayload); err != nil {
		t.Fatalf("unmarshal ok JSON: %v", err)
	}
	if !okPayload.OK || !strings.HasPrefix(okPayload.RedirectTo, cbURI+"?") || !strings.Contains(okPayload.RedirectTo, "code=") {
		t.Fatalf("unexpected redirect_to payload: %#v", okPayload)
	}
}
