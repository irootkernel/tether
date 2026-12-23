package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"tether/internal/config"
	"tether/internal/tide"
)

const (
	MaxPairingWindowSec = 300
	AuthCodeTTL         = 60 * time.Second
	AccessTokenTTL      = 3600 * time.Second
	MaxPairingFailures  = 3
)

var pkceVerifierRe = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// AccessTokenRecord stores only the SHA-256 digest and expiry of an issued Bearer token.
type AccessTokenRecord struct {
	TokenSHA256 string `json:"token_sha256"`
	ExpiresAt   string `json:"expires_at"`
	IssuedAt    string `json:"issued_at"`
}

// ClientRecord is persisted in <TETHER_HOME>/oauth/client.json (mode 0600) with zero plaintext secrets.
type ClientRecord struct {
	ClientID           string              `json:"client_id"`
	ClientSecretSHA256 string              `json:"client_secret_sha256"`
	RedirectURI        string              `json:"redirect_uri"`
	CreatedAt          string              `json:"created_at"`
	RefreshTokenSHA256 string              `json:"refresh_token_sha256,omitempty"`
	AccessTokens       []AccessTokenRecord `json:"access_tokens,omitempty"`
}

// InitClientResult is returned once to the local operator when running `tether oauth init-client`.
type InitClientResult struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RedirectURI  string `json:"redirect_uri"`
	ClientFile   string `json:"client_file"`
}

// PairWindowResult is returned to the local operator when opening a <= 300s pairing window via `tether oauth pair`.
type PairWindowResult struct {
	ClientID    string `json:"client_id"`
	RedirectURI string `json:"redirect_uri"`
	PairingCode string `json:"pairing_code"`
	ExpiresAt   string `json:"expires_at"`
	TTLSeconds  int    `json:"ttl_seconds"`
}

// StatusReport summarizes OAuth pairing and token state without exposing any secret values.
type StatusReport struct {
	ClientConfigured   bool   `json:"client_configured"`
	ClientID           string `json:"client_id,omitempty"`
	RedirectURI        string `json:"redirect_uri,omitempty"`
	PairingWindow      string `json:"pairing_window"`
	PairingExpiresAt   string `json:"pairing_expires_at,omitempty"`
	ActiveAccessTokens int    `json:"active_access_tokens"`
	HasRefreshToken    bool   `json:"has_refresh_token"`
}

type pairingLease struct {
	codeSHA256 [32]byte
	expiresAt  time.Time
	failures   int
}

type authCodeLease struct {
	clientID      string
	redirectURI   string
	codeChallenge string
	expiresAt     time.Time
}

// Provider serves single-owner OAuth 2.1 (PKCE S256) endpoints and local UDS pairing/revocation routes.
type Provider struct {
	mu        sync.Mutex
	home      string
	clock     func() time.Time
	audit     *AuditLogger
	pairing   *pairingLease
	authCodes map[string]authCodeLease
}

// NewProvider creates an OAuth 2.1 provider backed by <TETHER_HOME>/oauth/client.json.
func NewProvider(home string, clock func() time.Time) *Provider {
	if clock == nil {
		clock = time.Now
	}
	return &Provider{
		home:      home,
		clock:     clock,
		audit:     NewAuditLogger(home, clock),
		authCodes: make(map[string]authCodeLease),
	}
}

// ValidateRedirectURI enforces RFC 8252 / OAuth 2.1 redirect URI rules (https:// or literal loopback http://, no fragment).
func ValidateRedirectURI(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("redirect_uri must not be empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || u.Fragment != "" {
		return fmt.Errorf("invalid redirect_uri %q: must be an absolute URL without #fragment", raw)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		ip := net.ParseIP(host)
		if ip != nil && ip.IsLoopback() {
			return nil
		}
		return fmt.Errorf("http redirect_uri %q is permitted only for literal loopback IPs", raw)
	default:
		return fmt.Errorf("redirect_uri %q must use https://", raw)
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func constantTimeEqualDigest(candidatePlain, expectedHex string) bool {
	if len(expectedHex) != 64 {
		return false
	}
	candHex := sha256Hex(candidatePlain)
	return subtle.ConstantTimeCompare([]byte(candHex), []byte(expectedHex)) == 1
}

func normalizePairingCode(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if r == '-' || r == ' ' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func randomBase64URL(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// InitClientFile generates fresh static single-owner client credentials and writes SHA-256 digests to <TETHER_HOME>/oauth/client.json (0600).
func InitClientFile(home, redirectURI string, now time.Time) (InitClientResult, error) {
	if err := ValidateRedirectURI(redirectURI); err != nil {
		return InitClientResult{}, err
	}
	if err := config.EnsureHomeDirs(home, "oauth", "logs"); err != nil {
		return InitClientResult{}, err
	}
	if now.IsZero() {
		now = time.Now()
	}

	idHex, err := randomHex(12)
	if err != nil {
		return InitClientResult{}, err
	}
	secret, err := randomBase64URL(32)
	if err != nil {
		return InitClientResult{}, err
	}

	clientID := "tether_" + idHex
	rec := ClientRecord{
		ClientID:           clientID,
		ClientSecretSHA256: sha256Hex(secret),
		RedirectURI:        strings.TrimSpace(redirectURI),
		CreatedAt:          now.UTC().Format(time.RFC3339),
	}
	if err := saveClientRecord(home, rec); err != nil {
		return InitClientResult{}, err
	}
	_ = NewAuditLogger(home, func() time.Time { return now }).Log("oauth", "init_client", "ok", map[string]any{
		"client_id":    clientID,
		"redirect_uri": rec.RedirectURI,
	})
	return InitClientResult{
		ClientID:     clientID,
		ClientSecret: secret,
		RedirectURI:  rec.RedirectURI,
		ClientFile:   config.OAuthClientPath(home),
	}, nil
}

// ReadStatusReadOnly inspects persisted OAuth state without creating directories or mutating files.
func ReadStatusReadOnly(home string, now time.Time) (StatusReport, error) {
	if _, _, err := config.ValidateSocketBudget(home); err != nil {
		return StatusReport{}, err
	}
	if err := config.VerifyHomeReadOnly(home); err != nil {
		return StatusReport{}, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	rec, exists, err := loadClientRecordReadOnly(home)
	if err != nil {
		return StatusReport{}, err
	}
	if !exists {
		return StatusReport{
			ClientConfigured: false,
			PairingWindow:    "closed",
		}, nil
	}
	active := countActiveAccessTokens(rec.AccessTokens, now)
	return StatusReport{
		ClientConfigured:   true,
		ClientID:           rec.ClientID,
		RedirectURI:        rec.RedirectURI,
		PairingWindow:      "closed",
		ActiveAccessTokens: active,
		HasRefreshToken:    rec.RefreshTokenSHA256 != "",
	}, nil
}

// RevokeTokensFile clears all persisted access and refresh token digests on disk when the daemon is stopped.
func RevokeTokensFile(home string, now time.Time) (bool, error) {
	if _, _, err := config.ValidateSocketBudget(home); err != nil {
		return false, err
	}
	if err := config.VerifyHomeReadOnly(home); err != nil {
		return false, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	rec, exists, err := loadClientRecordReadOnly(home)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	rec.RefreshTokenSHA256 = ""
	rec.AccessTokens = nil
	if err := saveClientRecord(home, rec); err != nil {
		return false, err
	}
	_ = NewAuditLogger(home, func() time.Time { return now }).Log("oauth", "revoke", "ok", map[string]any{
		"client_id": rec.ClientID,
	})
	return true, nil
}

func loadClientRecordReadOnly(home string) (ClientRecord, bool, error) {
	p := config.OAuthClientPath(home)
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ClientRecord{}, false, nil
		}
		return ClientRecord{}, false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return ClientRecord{}, false, fmt.Errorf("oauth client file %s must be a non-symlink regular file", p)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return ClientRecord{}, false, fmt.Errorf("oauth client file %s has insecure permissions %04o (expected 0600)", p, fi.Mode().Perm())
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return ClientRecord{}, false, err
	}
	var rec ClientRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return ClientRecord{}, true, fmt.Errorf("invalid oauth client.json: %w", err)
	}
	return rec, true, nil
}

func saveClientRecord(home string, rec ClientRecord) error {
	if err := config.EnsureHomeDirs(home, "oauth"); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic0600(config.OAuthClientPath(home), append(raw, '\n'))
}

func countActiveAccessTokens(tokens []AccessTokenRecord, now time.Time) int {
	n := 0
	for _, t := range tokens {
		exp, err := time.Parse(time.RFC3339, t.ExpiresAt)
		if err == nil && now.Before(exp) {
			n++
		}
	}
	return n
}

func pruneActiveAccessTokens(tokens []AccessTokenRecord, now time.Time) []AccessTokenRecord {
	var out []AccessTokenRecord
	for _, t := range tokens {
		exp, err := time.Parse(time.RFC3339, t.ExpiresAt)
		if err == nil && now.Before(exp) {
			out = append(out, t)
		}
	}
	return out
}

// InitClient rotates client credentials in-daemon and closes any active pairing/code leases.
func (p *Provider) InitClient(redirectURI string) (InitClientResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	res, err := InitClientFile(p.home, redirectURI, p.clock())
	if err != nil {
		return InitClientResult{}, err
	}
	p.pairing = nil
	p.authCodes = make(map[string]authCodeLease)
	return res, nil
}

// OpenPairingWindow mints a 32-byte CSPRNG one-time pairing secret formatted in 8 groups, expiring in <= 300s.
func (p *Provider) OpenPairingWindow(ttlSec int) (PairWindowResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if ttlSec <= 0 || ttlSec > MaxPairingWindowSec {
		ttlSec = MaxPairingWindowSec
	}
	rec, exists, err := loadClientRecordReadOnly(p.home)
	if err != nil {
		return PairWindowResult{}, err
	}
	if !exists || rec.ClientID == "" {
		return PairWindowResult{}, errors.New("OAuth client is not initialized; run `tether oauth init-client --redirect-uri <uri>` first")
	}

	// Mint 32 CSPRNG bytes and render an 8-group human pairing code (8 x 8 uppercase hex chars = 256 bits).
	rawHex, err := randomHex(32)
	if err != nil {
		return PairWindowResult{}, err
	}
	upper := strings.ToUpper(rawHex)
	groups := make([]string, 8)
	for i := 0; i < 8; i++ {
		groups[i] = upper[i*8 : (i+1)*8]
	}
	displayCode := strings.Join(groups, "-")
	normalized := normalizePairingCode(displayCode)

	now := p.clock()
	exp := now.Add(time.Duration(ttlSec) * time.Second)
	p.pairing = &pairingLease{
		codeSHA256: sha256.Sum256([]byte(normalized)),
		expiresAt:  exp,
	}

	_ = p.audit.Log("oauth", "pair_window_opened", "ok", map[string]any{
		"client_id":   rec.ClientID,
		"ttl_seconds": ttlSec,
		"expires_at":  exp.UTC().Format(time.RFC3339),
	})

	return PairWindowResult{
		ClientID:    rec.ClientID,
		RedirectURI: rec.RedirectURI,
		PairingCode: displayCode,
		ExpiresAt:   exp.UTC().Format(time.RFC3339),
		TTLSeconds:  ttlSec,
	}, nil
}

// Status returns live OAuth client, pairing window, and token counts.
func (p *Provider) Status() (StatusReport, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.clock()
	rep, err := ReadStatusReadOnly(p.home, now)
	if err != nil {
		return StatusReport{}, err
	}
	if p.pairing != nil {
		if now.Before(p.pairing.expiresAt) {
			rep.PairingWindow = "open"
			rep.PairingExpiresAt = p.pairing.expiresAt.UTC().Format(time.RFC3339)
		} else {
			p.pairing = nil
		}
	}
	return rep, nil
}

// Revoke clears all issued access tokens, refresh tokens, auth codes, and active pairing windows immediately.
func (p *Provider) Revoke() (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.pairing = nil
	p.authCodes = make(map[string]authCodeLease)
	return RevokeTokensFile(p.home, p.clock())
}

// VerifyBearerToken validates an `Authorization: Bearer <token>` header in constant time against unexpired access tokens.
func (p *Provider) VerifyBearerToken(authHeader string) bool {
	scheme, token, ok := strings.Cut(strings.TrimSpace(authHeader), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	rec, exists, err := loadClientRecordReadOnly(p.home)
	if err != nil || !exists {
		return false
	}
	now := p.clock()
	candHex := sha256Hex(token)
	matched := 0
	for _, entry := range rec.AccessTokens {
		exp, parseErr := time.Parse(time.RFC3339, entry.ExpiresAt)
		if parseErr != nil || !now.Before(exp) || len(entry.TokenSHA256) != 64 {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(candHex), []byte(entry.TokenSHA256)) == 1 {
			matched = 1
		}
	}
	return matched == 1
}

// RegisterUDS mounts local UDS OAuth management routes (`/v1/oauth/init-client`, `/v1/oauth/pair`, `/v1/oauth/status`, `/v1/oauth/revoke`).
func (p *Provider) RegisterUDS(mux *http.ServeMux) {
	mux.HandleFunc("/v1/oauth/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = tide.WriteEnvelopeError(w, "METHOD_NOT_ALLOWED", "use GET /v1/oauth/status", false)
			return
		}
		st, err := p.Status()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = tide.WriteEnvelopeError(w, "OAUTH_STATUS_FAILED", err.Error(), false)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = tide.WriteEnvelopeOK(w, st)
	})

	mux.HandleFunc("/v1/oauth/init-client", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = tide.WriteEnvelopeError(w, "METHOD_NOT_ALLOWED", "use POST /v1/oauth/init-client", false)
			return
		}
		var body struct {
			RedirectURI string `json:"redirect_uri"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = tide.WriteEnvelopeError(w, "INVALID_REQUEST", "invalid JSON body", false)
			return
		}
		res, err := p.InitClient(body.RedirectURI)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = tide.WriteEnvelopeError(w, "OAUTH_INIT_CLIENT_FAILED", err.Error(), false)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = tide.WriteEnvelopeOK(w, res)
	})

	mux.HandleFunc("/v1/oauth/pair", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = tide.WriteEnvelopeError(w, "METHOD_NOT_ALLOWED", "use POST /v1/oauth/pair", false)
			return
		}
		var body struct {
			TTLSeconds int `json:"ttl_seconds"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		res, err := p.OpenPairingWindow(body.TTLSeconds)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = tide.WriteEnvelopeError(w, "OAUTH_PAIR_FAILED", err.Error(), false)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = tide.WriteEnvelopeOK(w, res)
	})

	mux.HandleFunc("/v1/oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = tide.WriteEnvelopeError(w, "METHOD_NOT_ALLOWED", "use POST /v1/oauth/revoke", false)
			return
		}
		revoked, err := p.Revoke()
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_ = tide.WriteEnvelopeError(w, "OAUTH_REVOKE_FAILED", err.Error(), false)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = tide.WriteEnvelopeOK(w, map[string]any{
			"revoked":        revoked,
			"pairing_window": "closed",
		})
	})
}

// RegisterHTTP mounts RFC 8414 metadata, closed-by-default `/oauth/authorize`, and `/oauth/token` on the loopback HTTP mux.
func (p *Provider) RegisterHTTP(mux *http.ServeMux) {
	mux.HandleFunc("/.well-known/oauth-authorization-server", p.handleMetadata)
	mux.HandleFunc("/oauth/authorize", p.handleAuthorize)
	mux.HandleFunc("/oauth/token", p.handleToken)
}

func (p *Provider) resolveBaseURL(r *http.Request) string {
	cfg, _, err := config.Show(p.home)
	if err == nil && cfg.PublicBaseURL != "" {
		return strings.TrimRight(cfg.PublicBaseURL, "/")
	}
	scheme := "http"
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = config.DefaultListenAddr
	}
	return scheme + "://" + host
}

func (p *Provider) handleMetadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	base := p.resolveBaseURL(r)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = tide.WriteJSON(w, map[string]any{
		"issuer":                                base,
		"authorization_endpoint":                base + "/oauth/authorize",
		"token_endpoint":                        base + "/oauth/token",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_post", "client_secret_basic"},
	})
}

func (p *Provider) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")

	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.clock()
	if p.pairing == nil || !now.Before(p.pairing.expiresAt) {
		p.pairing = nil
		_ = p.audit.Log("oauth", "authorize", "denied_window_closed", map[string]any{"method": r.Method})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = tide.WriteJSON(w, map[string]any{
			"error":             "access_denied",
			"error_code":        "PAIRING_WINDOW_CLOSED",
			"error_description": "OAuth pairing window is closed; run `tether oauth pair` on the local Mac first.",
		})
		return
	}

	rec, exists, err := loadClientRecordReadOnly(p.home)
	if err != nil || !exists {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = tide.WriteJSON(w, map[string]any{
			"error":             "unauthorized_client",
			"error_code":        "CLIENT_NOT_CONFIGURED",
			"error_description": "OAuth client is not configured.",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := r.ParseForm(); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = tide.WriteJSON(w, map[string]any{"error": "invalid_request", "error_description": "malformed authorize parameters"})
		return
	}

	responseType := r.FormValue("response_type")
	clientID := r.FormValue("client_id")
	redirectURI := r.FormValue("redirect_uri")
	codeChallenge := r.FormValue("code_challenge")
	codeChallengeMethod := r.FormValue("code_challenge_method")
	state := r.FormValue("state")
	submittedCode := r.FormValue("pairing_code")

	clientMatch := subtle.ConstantTimeCompare([]byte(sha256Hex(clientID)), []byte(sha256Hex(rec.ClientID))) == 1
	if !clientMatch || redirectURI != rec.RedirectURI {
		_ = p.audit.Log("oauth", "authorize", "denied_client_or_redirect", map[string]any{"client_id": clientID})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = tide.WriteJSON(w, map[string]any{
			"error":             "invalid_request",
			"error_description": "client_id or redirect_uri does not match registered single-owner client",
		})
		return
	}
	if responseType != "code" {
		writeAuthorizeRedirectError(w, r, redirectURI, state, "unsupported_response_type", "response_type must be code")
		return
	}
	if codeChallengeMethod != "S256" || len(codeChallenge) < 43 || len(codeChallenge) > 128 {
		writeAuthorizeRedirectError(w, r, redirectURI, state, "invalid_request", "PKCE S256 code_challenge is required")
		return
	}

	if r.Method == http.MethodGet && strings.TrimSpace(submittedCode) == "" {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>Tether OAuth Pairing</title></head><body><h1>Authorize Tether MCP Connection</h1><p>Enter the one-time pairing code displayed by <code>tether oauth pair</code> in your Mac terminal.</p><form method="post" action="/oauth/authorize"><input type="hidden" name="response_type" value="%s"><input type="hidden" name="client_id" value="%s"><input type="hidden" name="redirect_uri" value="%s"><input type="hidden" name="code_challenge" value="%s"><input type="hidden" name="code_challenge_method" value="%s"><input type="hidden" name="state" value="%s"><label>Pairing Code: <input type="password" name="pairing_code" autocomplete="off" required autofocus></label> <button type="submit">Connect</button></form></body></html>`,
			html.EscapeString(responseType),
			html.EscapeString(clientID),
			html.EscapeString(redirectURI),
			html.EscapeString(codeChallenge),
			html.EscapeString(codeChallengeMethod),
			html.EscapeString(state),
		)
		return
	}

	normSubmitted := normalizePairingCode(submittedCode)
	subSum := sha256.Sum256([]byte(normSubmitted))
	if subtle.ConstantTimeCompare(subSum[:], p.pairing.codeSHA256[:]) != 1 {
		p.pairing.failures++
		if p.pairing.failures >= MaxPairingFailures {
			p.pairing = nil
		}
		_ = p.audit.Log("oauth", "authorize", "denied_bad_pairing_code", map[string]any{"client_id": clientID})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = tide.WriteJSON(w, map[string]any{
			"error":             "access_denied",
			"error_code":        "INVALID_PAIRING_CODE",
			"error_description": "Invalid one-time pairing code.",
		})
		return
	}

	// Consume the one-time pairing lease immediately and mint a single-use 60s authorization code.
	p.pairing = nil
	p.pruneExpiredAuthCodesLocked(now)

	authCode, err := randomBase64URL(32)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	p.authCodes[sha256Hex(authCode)] = authCodeLease{
		clientID:      rec.ClientID,
		redirectURI:   rec.RedirectURI,
		codeChallenge: codeChallenge,
		expiresAt:     now.Add(AuthCodeTTL),
	}

	_ = p.audit.Log("oauth", "authorize", "code_issued", map[string]any{"client_id": rec.ClientID})

	target, err := url.Parse(redirectURI)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	q := target.Query()
	q.Set("code", authCode)
	if state != "" {
		q.Set("state", state)
	}
	target.RawQuery = q.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

func writeAuthorizeRedirectError(w http.ResponseWriter, r *http.Request, redirectURI, state, errCode, desc string) {
	target, err := url.Parse(redirectURI)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	q := target.Query()
	q.Set("error", errCode)
	q.Set("error_description", desc)
	if state != "" {
		q.Set("state", state)
	}
	target.RawQuery = q.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

func (p *Provider) pruneExpiredAuthCodesLocked(now time.Time) {
	for k, v := range p.authCodes {
		if !now.Before(v.expiresAt) {
			delete(p.authCodes, k)
		}
	}
}

func (p *Provider) handleToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = tide.WriteJSON(w, map[string]any{"error": "invalid_request", "error_description": "POST required"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = tide.WriteJSON(w, map[string]any{"error": "invalid_request", "error_description": "malformed form body"})
		return
	}

	clientID, clientSecret, ok := extractClientCredentials(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Basic realm="tether"`)
		w.WriteHeader(http.StatusUnauthorized)
		_ = tide.WriteJSON(w, map[string]any{"error": "invalid_client", "error_description": "missing client credentials"})
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	rec, exists, err := loadClientRecordReadOnly(p.home)
	if err != nil || !exists {
		w.WriteHeader(http.StatusUnauthorized)
		_ = tide.WriteJSON(w, map[string]any{"error": "invalid_client", "error_description": "client not registered"})
		return
	}

	idOK := subtle.ConstantTimeCompare([]byte(sha256Hex(clientID)), []byte(sha256Hex(rec.ClientID))) == 1
	secOK := constantTimeEqualDigest(clientSecret, rec.ClientSecretSHA256)
	if !idOK || !secOK {
		_ = p.audit.Log("oauth", "token", "denied_invalid_client", map[string]any{"client_id": clientID})
		w.Header().Set("WWW-Authenticate", `Basic realm="tether"`)
		w.WriteHeader(http.StatusUnauthorized)
		_ = tide.WriteJSON(w, map[string]any{"error": "invalid_client", "error_description": "invalid client credentials"})
		return
	}

	now := p.clock()
	p.pruneExpiredAuthCodesLocked(now)
	grantType := r.PostFormValue("grant_type")

	switch grantType {
	case "authorization_code":
		rawCode := r.PostFormValue("code")
		redirectURI := r.PostFormValue("redirect_uri")
		verifier := r.PostFormValue("code_verifier")

		codeKey := sha256Hex(rawCode)
		lease, found := p.authCodes[codeKey]
		delete(p.authCodes, codeKey) // Single-use: consume regardless of subsequent verification result.

		if !found || !now.Before(lease.expiresAt) || redirectURI != lease.redirectURI {
			_ = p.audit.Log("oauth", "token_authorization_code", "denied_invalid_code", map[string]any{"client_id": rec.ClientID})
			w.WriteHeader(http.StatusBadRequest)
			_ = tide.WriteJSON(w, map[string]any{"error": "invalid_grant", "error_description": "invalid or expired authorization code"})
			return
		}
		if !verifyPKCES256(verifier, lease.codeChallenge) {
			_ = p.audit.Log("oauth", "token_authorization_code", "denied_pkce_mismatch", map[string]any{"client_id": rec.ClientID})
			w.WriteHeader(http.StatusBadRequest)
			_ = tide.WriteJSON(w, map[string]any{"error": "invalid_grant", "error_description": "PKCE S256 verification failed"})
			return
		}

		accessToken, err := randomBase64URL(32)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		refreshToken, err := randomBase64URL(32)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		rec.AccessTokens = append(pruneActiveAccessTokens(rec.AccessTokens, now), AccessTokenRecord{
			TokenSHA256: sha256Hex(accessToken),
			IssuedAt:    now.UTC().Format(time.RFC3339),
			ExpiresAt:   now.Add(AccessTokenTTL).UTC().Format(time.RFC3339),
		})
		rec.RefreshTokenSHA256 = sha256Hex(refreshToken)
		if err := saveClientRecord(p.home, rec); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		_ = p.audit.Log("oauth", "token_authorization_code", "issued", map[string]any{"client_id": rec.ClientID})
		_ = tide.WriteJSON(w, map[string]any{
			"access_token":  accessToken,
			"token_type":    "Bearer",
			"expires_in":    int(AccessTokenTTL.Seconds()),
			"refresh_token": refreshToken,
		})

	case "refresh_token":
		submittedRefresh := r.PostFormValue("refresh_token")
		if submittedRefresh == "" || rec.RefreshTokenSHA256 == "" || !constantTimeEqualDigest(submittedRefresh, rec.RefreshTokenSHA256) {
			_ = p.audit.Log("oauth", "token_refresh", "denied_invalid_refresh_token", map[string]any{"client_id": rec.ClientID})
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			w.WriteHeader(http.StatusUnauthorized)
			_ = tide.WriteJSON(w, map[string]any{"error": "invalid_token", "error_description": "refresh token is invalid or revoked"})
			return
		}

		accessToken, err := randomBase64URL(32)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		// Preserve RefreshTokenSHA256 without rotation and return the exact same refresh_token!
		rec.AccessTokens = append(pruneActiveAccessTokens(rec.AccessTokens, now), AccessTokenRecord{
			TokenSHA256: sha256Hex(accessToken),
			IssuedAt:    now.UTC().Format(time.RFC3339),
			ExpiresAt:   now.Add(AccessTokenTTL).UTC().Format(time.RFC3339),
		})
		if err := saveClientRecord(p.home, rec); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		_ = p.audit.Log("oauth", "token_refresh", "issued_stable_refresh", map[string]any{"client_id": rec.ClientID})
		_ = tide.WriteJSON(w, map[string]any{
			"access_token":  accessToken,
			"token_type":    "Bearer",
			"expires_in":    int(AccessTokenTTL.Seconds()),
			"refresh_token": submittedRefresh,
		})

	default:
		w.WriteHeader(http.StatusBadRequest)
		_ = tide.WriteJSON(w, map[string]any{"error": "unsupported_grant_type", "error_description": "supported grant_types: authorization_code, refresh_token"})
	}
}

func extractClientCredentials(r *http.Request) (string, string, bool) {
	if user, pass, hasBasic := r.BasicAuth(); hasBasic {
		decUser, err1 := url.QueryUnescape(user)
		decPass, err2 := url.QueryUnescape(pass)
		if err1 == nil && err2 == nil {
			return decUser, decPass, true
		}
		return user, pass, true
	}
	id := r.PostFormValue("client_id")
	sec := r.PostFormValue("client_secret")
	if id != "" && sec != "" {
		return id, sec, true
	}
	return "", "", false
}

func verifyPKCES256(verifier, expectedChallenge string) bool {
	if !pkceVerifierRe.MatchString(verifier) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(expectedChallenge)) == 1
}
