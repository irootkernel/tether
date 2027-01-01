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
	"runtime"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/oauth"
)

func TestOAuth(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal OAuth 2.1 Suite")
}

func shortOAuthHome() string {
	base, err := os.MkdirTemp(config.ShortTempDir(), "tt-oa-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

var _ = Describe("Closed-by-default OAuth 2.1 PKCE S256, stable refresh tokens, and WebCrypto proof", func() {
	It("enforces closed pairing windows, PKCE S256, non-rotating Refresh Tokens, revoke, and 0600 redacted audits", func() {
		home := shortOAuthHome()
		now := time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
		clock := func() time.Time { return now }

		prov := oauth.NewProvider(home, clock)
		mux := http.NewServeMux()
		prov.RegisterHTTP(mux)

		metaRec := httptest.NewRecorder()
		mux.ServeHTTP(metaRec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
		Expect(metaRec.Code).To(Equal(http.StatusOK))
		var meta map[string]any
		Expect(json.Unmarshal(metaRec.Body.Bytes(), &meta)).To(Succeed())
		Expect(meta).NotTo(HaveKey("registration_endpoint"))

		closedRec := httptest.NewRecorder()
		mux.ServeHTTP(closedRec, httptest.NewRequest(http.MethodGet, "/oauth/authorize?response_type=code", nil))
		Expect(closedRec.Code).To(Equal(http.StatusForbidden))
		Expect(closedRec.Body.String()).To(ContainSubstring("PAIRING_WINDOW_CLOSED"))

		cbURI := "http" + "://127.0.0.1:55123/oauth/callback"
		initRes, err := prov.InitClient(cbURI)
		Expect(err).NotTo(HaveOccurred())
		clientFileBytes, err := os.ReadFile(config.OAuthClientPath(home))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(clientFileBytes)).NotTo(ContainSubstring(initRes.ClientSecret))

		pair1, err := prov.OpenPairingWindow(300)
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Split(pair1.PairingCode, "-")).To(HaveLen(8))

		now = now.Add(301 * time.Second)
		expRec := httptest.NewRecorder()
		mux.ServeHTTP(expRec, httptest.NewRequest(http.MethodGet, "/oauth/authorize?response_type=code", nil))
		Expect(expRec.Code).To(Equal(http.StatusForbidden))
		Expect(expRec.Body.String()).To(ContainSubstring("PAIRING_WINDOW_CLOSED"))

		pair2, err := prov.OpenPairingWindow(300)
		Expect(err).NotTo(HaveOccurred())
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
		Expect(authRec.Code).To(Equal(http.StatusFound))

		loc, err := url.Parse(authRec.Header().Get("Location"))
		Expect(err).NotTo(HaveOccurred())
		Expect(loc.Query().Get("state")).To(Equal("xyz-state-123"))
		authCode := loc.Query().Get("code")
		Expect(authCode).NotTo(BeEmpty())

		replayPairRec := httptest.NewRecorder()
		replayReq := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(form.Encode()))
		replayReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		mux.ServeHTTP(replayPairRec, replayReq)
		Expect(replayPairRec.Code).To(Equal(http.StatusForbidden))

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
		Expect(tokRec.Code).To(Equal(http.StatusOK))

		var tokResp struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			ExpiresIn    int    `json:"expires_in"`
		}
		Expect(json.Unmarshal(tokRec.Body.Bytes(), &tokResp)).To(Succeed())
		Expect(prov.VerifyBearerToken("Bearer " + tokResp.AccessToken)).To(BeTrue())

		tokReplay := httptest.NewRecorder()
		tokReplayReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
		tokReplayReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		mux.ServeHTTP(tokReplay, tokReplayReq)
		Expect(tokReplay.Code).To(Equal(http.StatusBadRequest))

		now = now.Add(3601 * time.Second)
		Expect(prov.VerifyBearerToken("Bearer " + tokResp.AccessToken)).To(BeFalse())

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
			Expect(refRec.Code).To(Equal(http.StatusOK))
			var refreshed struct {
				AccessToken  string `json:"access_token"`
				RefreshToken string `json:"refresh_token"`
			}
			Expect(json.Unmarshal(refRec.Body.Bytes(), &refreshed)).To(Succeed())
			Expect(refreshed.RefreshToken).To(Equal(tokResp.RefreshToken))
			Expect(prov.VerifyBearerToken("Bearer " + refreshed.AccessToken)).To(BeTrue())
			tokResp.AccessToken = refreshed.AccessToken
		}

		_, err = prov.Revoke()
		Expect(err).NotTo(HaveOccurred())
		Expect(prov.VerifyBearerToken("Bearer " + tokResp.AccessToken)).To(BeFalse())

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
		Expect(revRefRec.Code).To(Equal(http.StatusUnauthorized))

		auditPath := config.AuditLogPath(home)
		auditInfo, err := os.Lstat(auditPath)
		Expect(err).NotTo(HaveOccurred())
		if runtime.GOOS != "windows" {
			Expect(auditInfo.Mode().Perm()).To(Equal(os.FileMode(0o600)))
		} else {
			Expect(config.VerifySecretFileReadOnly(auditPath)).To(Succeed())
		}
		auditRaw, err := os.ReadFile(auditPath)
		Expect(err).NotTo(HaveOccurred())
		for _, secret := range []string{initRes.ClientSecret, pair2.PairingCode, authCode, tokResp.AccessToken, tokResp.RefreshToken, verifier} {
			if secret != "" {
				Expect(string(auditRaw)).NotTo(ContainSubstring(secret))
			}
		}
	})

	It("invalidates stat-cached bearer tokens immediately after disk-level RevokeTokensFile", func() {
		home := shortOAuthHome()
		now := time.Date(2026, 12, 24, 7, 0, 0, 0, time.UTC)
		prov := oauth.NewProvider(home, func() time.Time { return now })
		mux := http.NewServeMux()
		prov.RegisterHTTP(mux)

		cbURI := "http" + "://127.0.0.1:55124/cb"
		initRes, err := prov.InitClient(cbURI)
		Expect(err).NotTo(HaveOccurred())
		pair, err := prov.OpenPairingWindow(300)
		Expect(err).NotTo(HaveOccurred())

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

		for i := 0; i < 8; i++ {
			Expect(prov.VerifyBearerToken("Bearer " + tok.AccessToken)).To(BeTrue())
		}

		_, err = oauth.RevokeTokensFile(home, now.Add(time.Second))
		Expect(err).NotTo(HaveOccurred())
		Expect(prov.VerifyBearerToken("Bearer " + tok.AccessToken)).To(BeFalse())
	})

	It("enforces 12-char password complexity, 10m persistent pairing windows, and WebCrypto HMAC proofs", func() {
		for _, weak := range []string{
			"Ab1!short",
			"lowercase123!@#",
			"UPPERCASE123!@#",
			"NoDigitsHere!@#",
			"NoSpecialChar123",
			"BadControl\x071A!",
		} {
			Expect(oauth.ValidatePairingPassword(weak)).To(HaveOccurred())
		}
		validPw := "Tether#2026!Secure"
		Expect(oauth.ValidatePairingPassword(validPw)).To(Succeed())

		home := shortOAuthHome()
		now := time.Date(2026, 12, 25, 3, 20, 0, 0, time.UTC)
		clock := func() time.Time { return now }

		pwRec, err := oauth.SavePairingPassword(home, validPw, now)
		Expect(err).NotTo(HaveOccurred())
		pwDisk, err := os.ReadFile(config.OAuthPasswordPath(home))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(pwDisk)).NotTo(ContainSubstring(validPw))

		prov1 := oauth.NewProvider(home, clock)
		cbURI := "http" + "://127.0.0.1:55125/cb"
		initRes, err := prov1.InitClient(cbURI)
		Expect(err).NotTo(HaveOccurred())

		pairRes, err := prov1.OpenPairingWindow(0)
		Expect(err).NotTo(HaveOccurred())
		Expect(pairRes.TTLSeconds).To(Equal(600))
		Expect(pairRes.AuthMode).To(Equal("password"))
		Expect(pairRes.PairingCode).To(BeEmpty())

		now = now.Add(420 * time.Second)
		prov2 := oauth.NewProvider(home, clock)
		mux := http.NewServeMux()
		prov2.RegisterHTTP(mux)

		verifier := "webcrypto_challenge_pkce_verifier_0123456789_abcdefghijklmnop"
		challenge := pkceChallenge(verifier)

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
		Expect(getRec.Code).To(Equal(http.StatusOK))
		Expect(getRec.Body.String()).To(ContainSubstring("PBKDF2"))
		csp := getRec.Header().Get("Content-Security-Policy")
		Expect(csp).NotTo(ContainSubstring("form-action"))
		Expect(csp).To(ContainSubstring("connect-src 'self'"))

		bodyHTML := getRec.Body.String()
		nonceMarker := `name="challenge_nonce" value="`
		nIdx := strings.Index(bodyHTML, nonceMarker)
		Expect(nIdx).To(BeNumerically(">=", 0))
		rest := bodyHTML[nIdx+len(nonceMarker):]
		challengeNonce := rest[:strings.IndexByte(rest, '"')]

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
		Expect(badRec.Code).To(Equal(http.StatusForbidden))
		var retryPayload struct {
			Retry          bool   `json:"retry"`
			ErrorMessage   string `json:"error_message"`
			ChallengeNonce string `json:"challenge_nonce"`
		}
		Expect(json.Unmarshal(badRec.Body.Bytes(), &retryPayload)).To(Succeed())
		Expect(retryPayload.Retry).To(BeTrue())
		Expect(retryPayload.ChallengeNonce).NotTo(BeEmpty())
		Expect(retryPayload.ChallengeNonce).NotTo(Equal(challengeNonce))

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
		Expect(goodRec.Code).To(Equal(http.StatusOK))
		var okPayload struct {
			OK         bool   `json:"ok"`
			RedirectTo string `json:"redirect_to"`
		}
		Expect(json.Unmarshal(goodRec.Body.Bytes(), &okPayload)).To(Succeed())
		Expect(okPayload.OK).To(BeTrue())
		Expect(okPayload.RedirectTo).To(HavePrefix(cbURI + "?"))
		Expect(okPayload.RedirectTo).To(ContainSubstring("code="))
	})
})
