package oauth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"tether/internal/config"
	"tether/internal/domain"
)

const (
	DefaultPairingWindowSec = 600
	MaxPairingWindowSec     = 600
	AuthCodeTTL             = 60 * time.Second
	AccessTokenTTL          = 3600 * time.Second
	MaxPairingFailures      = 5
	maxActiveChallenges     = 32
)

var pkceVerifierRe = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// InitClientResult is returned once to the local operator when running `tether oauth init-client`.
type InitClientResult struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RedirectURI  string `json:"redirect_uri"`
	ClientFile   string `json:"client_file"`
}

// PairWindowResult is returned to the local operator when opening a <= 600s (10m) pairing window via `tether oauth pair`.
type PairWindowResult struct {
	ClientID       string `json:"client_id"`
	RedirectURI    string `json:"redirect_uri"`
	AuthMode       string `json:"auth_mode"`
	PairingCode    string `json:"pairing_code,omitempty"`
	ExpiresAt      string `json:"expires_at"`
	ExpiresAtLocal string `json:"expires_at_local"`
	TTLSeconds     int    `json:"ttl_seconds"`
}

// StatusReport summarizes OAuth pairing, password, and token state without exposing any secret values.
type StatusReport struct {
	ClientConfigured      bool   `json:"client_configured"`
	PasswordConfigured    bool   `json:"password_configured"`
	ClientID              string `json:"client_id,omitempty"`
	RedirectURI           string `json:"redirect_uri,omitempty"`
	PairingWindow         string `json:"pairing_window"`
	PairingExpiresAt      string `json:"pairing_expires_at,omitempty"`
	PairingExpiresAtLocal string `json:"pairing_expires_at_local,omitempty"`
	ActiveAccessTokens    int    `json:"active_access_tokens"`
	HasRefreshToken       bool   `json:"has_refresh_token"`
}

// TokenPair represents an issued OAuth 2.1 Bearer access_token and non-rotating refresh_token.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}

// AuthorizeInput carries parsed OAuth 2.1 `/oauth/authorize` parameters into the domain service.
type AuthorizeInput struct {
	Method              string
	ResponseType        string
	ClientID            string
	RedirectURI         string
	CodeChallenge       string
	CodeChallengeMethod string
	State               string
	SubmittedPairCode   string
	ChallengeNonce      string
	PairingProof        string
}

// AuthorizeOutcome represents the domain decision for `/oauth/authorize` (render form, retry error, or redirect with code).
type AuthorizeOutcome struct {
	RenderForm       bool
	AuthMode         string
	SaltB64          string
	Iterations       int
	ChallengeNonce   string
	IsRetryError     bool
	ErrorMessage     string
	RedirectLocation string
}

type authCodeLease struct {
	clientID      string
	redirectURI   string
	codeChallenge string
	expiresAt     time.Time
}

// Provider implements the single-owner OAuth 2.1 (PKCE S256) domain state machine backed by ClientStore and PasswordRecord.
type Provider struct {
	mu         sync.Mutex
	home       string
	clock      func() time.Time
	store      *ClientStore
	audit      *AuditLogger
	challenges map[string]time.Time
	authCodes  map[string]authCodeLease
}

// NewProvider creates an OAuth 2.1 domain provider backed by <TETHER_HOME>/oauth/client.json and password.json.
func NewProvider(home string, clock func() time.Time) *Provider {
	if clock == nil {
		clock = time.Now
	}
	return &Provider{
		home:       home,
		clock:      clock,
		store:      NewClientStore(home),
		audit:      NewAuditLogger(home, clock),
		challenges: make(map[string]time.Time),
		authCodes:  make(map[string]authCodeLease),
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
		ip := net.ParseIP(u.Hostname())
		if ip != nil && ip.IsLoopback() {
			return nil
		}
		return fmt.Errorf("http redirect_uri %q is permitted only for literal loopback IPs", raw)
	default:
		return fmt.Errorf("redirect_uri %q must use https://", raw)
	}
}

// InitClientFile generates fresh static single-owner client credentials and writes SHA-256 digests to disk (0600).
func InitClientFile(home, redirectURI string, now time.Time) (InitClientResult, error) {
	p := NewProvider(home, func() time.Time {
		if now.IsZero() {
			return time.Now()
		}
		return now
	})
	return p.InitClient(redirectURI)
}

// OpenPairingWindowFile opens a disk-persisted pairing window when called offline before daemon startup.
func OpenPairingWindowFile(home string, ttlSec int, now time.Time) (PairWindowResult, error) {
	p := NewProvider(home, func() time.Time {
		if now.IsZero() {
			return time.Now()
		}
		return now
	})
	return p.OpenPairingWindow(ttlSec)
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
	hasPw := HasPairingPassword(home)
	rec, exists, err := NewClientStore(home).LoadReadOnly()
	if err != nil {
		return StatusReport{}, err
	}
	if !exists {
		return StatusReport{
			ClientConfigured:   false,
			PasswordConfigured: hasPw,
			PairingWindow:      "closed",
		}, nil
	}
	rep := StatusReport{
		ClientConfigured:   true,
		PasswordConfigured: hasPw,
		ClientID:           rec.ClientID,
		RedirectURI:        rec.RedirectURI,
		PairingWindow:      "closed",
		ActiveAccessTokens: countActiveAccessTokens(rec.AccessTokens, now),
		HasRefreshToken:    rec.RefreshTokenSHA256 != "",
	}
	if exp, ok := parseActivePairingExpiry(rec.PairingExpiresAt, now); ok {
		rep.PairingWindow = "open"
		rep.PairingExpiresAt = exp.UTC().Format(time.RFC3339)
		rep.PairingExpiresAtLocal = exp.In(time.Local).Format(time.RFC3339)
	}
	return rep, nil
}

// RevokeTokensFile clears all persisted access/refresh tokens and closes any open pairing window on disk.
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
	store := NewClientStore(home)
	rec, exists, err := store.LoadReadOnly()
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	rec.RefreshTokenSHA256 = ""
	rec.AccessTokens = nil
	rec.PairingExpiresAt = ""
	rec.PairingCodeSHA256 = ""
	rec.PairingFailures = 0
	if err := store.Save(rec); err != nil {
		return false, err
	}
	_ = NewAuditLogger(home, func() time.Time { return now }).Log("oauth", "revoke", "ok", map[string]any{
		"client_id": rec.ClientID,
	})
	return true, nil
}

// InitClient rotates client credentials in-daemon and closes any active pairing/code leases (preserving oauth/password.json).
func (p *Provider) InitClient(redirectURI string) (InitClientResult, error) {
	if err := ValidateRedirectURI(redirectURI); err != nil {
		return InitClientResult{}, err
	}
	if err := config.EnsureHomeDirs(p.home, "oauth", "logs"); err != nil {
		return InitClientResult{}, err
	}

	idHex, err := randomHex(12)
	if err != nil {
		return InitClientResult{}, err
	}
	secret, err := randomBase64URL(32)
	if err != nil {
		return InitClientResult{}, err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.clock()
	clientID := "tether_" + idHex
	rec := ClientRecord{
		ClientID:           clientID,
		ClientSecretSHA256: sha256Hex(secret),
		RedirectURI:        strings.TrimSpace(redirectURI),
		CreatedAt:          now.UTC().Format(time.RFC3339),
	}
	if err := p.store.Save(rec); err != nil {
		return InitClientResult{}, err
	}
	p.challenges = make(map[string]time.Time)
	p.authCodes = make(map[string]authCodeLease)

	_ = p.audit.Log("oauth", "init_client", "ok", map[string]any{
		"client_id":    clientID,
		"redirect_uri": rec.RedirectURI,
	})
	return InitClientResult{
		ClientID:     clientID,
		ClientSecret: secret,
		RedirectURI:  rec.RedirectURI,
		ClientFile:   config.OAuthClientPath(p.home),
	}, nil
}

// OpenPairingWindow opens a disk-persisted pairing window up to 600s (10m), using password auth when oauth/password.json is configured.
func (p *Provider) OpenPairingWindow(ttlSec int) (PairWindowResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if ttlSec <= 0 || ttlSec > MaxPairingWindowSec {
		ttlSec = DefaultPairingWindowSec
	}
	rec, exists, err := p.store.LoadReadOnly()
	if err != nil {
		return PairWindowResult{}, err
	}
	if !exists || rec.ClientID == "" {
		return PairWindowResult{}, errors.New("OAuth client is not initialized; run `tether oauth init-client --redirect-uri <uri>` first")
	}

	_, hasPw, pwErr := LoadPairingPasswordReadOnly(p.home)
	if pwErr != nil {
		return PairWindowResult{}, pwErr
	}

	now := p.clock()
	exp := now.Add(time.Duration(ttlSec) * time.Second)
	expUTC := exp.UTC().Format(time.RFC3339)
	expLocal := exp.In(time.Local).Format(time.RFC3339)

	authMode := "password"
	displayCode := ""
	rec.PairingExpiresAt = expUTC
	rec.PairingFailures = 0
	rec.PairingCodeSHA256 = ""

	if !hasPw {
		authMode = "code"
		rawHex, rErr := randomHex(32)
		if rErr != nil {
			return PairWindowResult{}, rErr
		}
		upper := strings.ToUpper(rawHex)
		groups := make([]string, 8)
		for i := 0; i < 8; i++ {
			groups[i] = upper[i*8 : (i+1)*8]
		}
		displayCode = strings.Join(groups, "-")
		rec.PairingCodeSHA256 = sha256Hex(normalizePairingCode(displayCode))
	}

	if err := p.store.Save(rec); err != nil {
		return PairWindowResult{}, err
	}
	p.challenges = make(map[string]time.Time)

	_ = p.audit.Log("oauth", "pair_window_opened", "ok", map[string]any{
		"client_id":   rec.ClientID,
		"auth_mode":   authMode,
		"ttl_seconds": ttlSec,
		"expires_at":  expUTC,
	})

	return PairWindowResult{
		ClientID:       rec.ClientID,
		RedirectURI:    rec.RedirectURI,
		AuthMode:       authMode,
		PairingCode:    displayCode,
		ExpiresAt:      expUTC,
		ExpiresAtLocal: expLocal,
		TTLSeconds:     ttlSec,
	}, nil
}

// Status returns live OAuth client, password configuration, pairing window, and token counts.
func (p *Provider) Status() (StatusReport, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, _, err := config.ValidateSocketBudget(p.home); err != nil {
		return StatusReport{}, err
	}
	if err := config.VerifyHomeReadOnly(p.home); err != nil {
		return StatusReport{}, err
	}

	now := p.clock()
	hasPw := HasPairingPassword(p.home)
	rec, exists, err := p.store.LoadReadOnly()
	if err != nil {
		return StatusReport{}, err
	}

	rep := StatusReport{
		ClientConfigured:   exists,
		PasswordConfigured: hasPw,
		PairingWindow:      "closed",
	}
	if exists {
		rep.ClientID = rec.ClientID
		rep.RedirectURI = rec.RedirectURI
		rep.ActiveAccessTokens = countActiveAccessTokens(rec.AccessTokens, now)
		rep.HasRefreshToken = rec.RefreshTokenSHA256 != ""
		if exp, ok := parseActivePairingExpiry(rec.PairingExpiresAt, now); ok {
			rep.PairingWindow = "open"
			rep.PairingExpiresAt = exp.UTC().Format(time.RFC3339)
			rep.PairingExpiresAtLocal = exp.In(time.Local).Format(time.RFC3339)
		}
	}
	return rep, nil
}

// Revoke clears all issued access tokens, refresh tokens, auth codes, and active pairing windows immediately.
func (p *Provider) Revoke() (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.challenges = make(map[string]time.Time)
	p.authCodes = make(map[string]authCodeLease)

	rec, exists, err := p.store.LoadReadOnly()
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	rec.RefreshTokenSHA256 = ""
	rec.AccessTokens = nil
	rec.PairingExpiresAt = ""
	rec.PairingCodeSHA256 = ""
	rec.PairingFailures = 0
	if err := p.store.Save(rec); err != nil {
		return false, err
	}
	_ = p.audit.Log("oauth", "revoke", "ok", map[string]any{"client_id": rec.ClientID})
	return true, nil
}

// VerifyBearerToken validates an `Authorization: Bearer <token>` header in constant time against stat-cached unexpired access tokens.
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

	rec, exists, err := p.store.LoadReadOnly()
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

func (p *Provider) issueChallengeNonceLocked(now, windowExp time.Time) (string, error) {
	for k, exp := range p.challenges {
		if !now.Before(exp) {
			delete(p.challenges, k)
		}
	}
	if len(p.challenges) >= maxActiveChallenges {
		for k := range p.challenges {
			delete(p.challenges, k)
			break
		}
	}
	nonce, err := randomHex(32)
	if err != nil {
		return "", err
	}
	p.challenges[nonce] = windowExp
	return nonce, nil
}

// Authorize evaluates a `/oauth/authorize` request against the persisted 10m pairing window, WebCrypto password challenge-response (or fallback code), and PKCE S256.
func (p *Provider) Authorize(in AuthorizeInput) (AuthorizeOutcome, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.clock()
	rec, exists, err := p.store.LoadReadOnly()
	if err != nil {
		return AuthorizeOutcome{}, err
	}

	pairExp, windowOpen := parseActivePairingExpiry(rec.PairingExpiresAt, now)
	if !exists || !windowOpen {
		if exists && rec.PairingExpiresAt != "" {
			rec.PairingExpiresAt = ""
			rec.PairingCodeSHA256 = ""
			rec.PairingFailures = 0
			_ = p.store.Save(rec)
		}
		p.challenges = make(map[string]time.Time)
		_ = p.audit.Log("oauth", "authorize", "denied_window_closed", map[string]any{"method": in.Method})
		return AuthorizeOutcome{}, domain.NewError("PAIRING_WINDOW_CLOSED", "OAuth pairing window is closed; run `tether oauth pair` on the local Mac first.")
	}

	clientMatch := subtle.ConstantTimeCompare([]byte(sha256Hex(in.ClientID)), []byte(sha256Hex(rec.ClientID))) == 1
	if !clientMatch || in.RedirectURI != rec.RedirectURI {
		_ = p.audit.Log("oauth", "authorize", "denied_client_or_redirect", map[string]any{"client_id": in.ClientID})
		return AuthorizeOutcome{}, domain.NewError("INVALID_CLIENT_OR_REDIRECT", "client_id or redirect_uri does not match registered single-owner client")
	}
	if in.ResponseType != "code" {
		return AuthorizeOutcome{RedirectLocation: buildErrorRedirect(in.RedirectURI, in.State, "unsupported_response_type", "response_type must be code")}, nil
	}
	if in.CodeChallengeMethod != "S256" || len(in.CodeChallenge) < 43 || len(in.CodeChallenge) > 128 {
		return AuthorizeOutcome{RedirectLocation: buildErrorRedirect(in.RedirectURI, in.State, "invalid_request", "PKCE S256 code_challenge is required")}, nil
	}

	pwRec, hasPw, pwErr := LoadPairingPasswordReadOnly(p.home)
	if pwErr != nil {
		return AuthorizeOutcome{}, pwErr
	}

	if in.Method == "GET" && strings.TrimSpace(in.SubmittedPairCode) == "" && strings.TrimSpace(in.PairingProof) == "" {
		if hasPw {
			nonce, nErr := p.issueChallengeNonceLocked(now, pairExp)
			if nErr != nil {
				return AuthorizeOutcome{}, nErr
			}
			return AuthorizeOutcome{
				RenderForm:     true,
				AuthMode:       "password",
				SaltB64:        pwRec.SaltB64,
				Iterations:     pwRec.Iterations,
				ChallengeNonce: nonce,
			}, nil
		}
		return AuthorizeOutcome{
			RenderForm: true,
			AuthMode:   "code",
		}, nil
	}

	if hasPw {
		proofOK := false
		nonce := strings.TrimSpace(in.ChallengeNonce)
		submittedProof := strings.TrimSpace(in.PairingProof)
		if nonce != "" && submittedProof != "" {
			if nonceExp, found := p.challenges[nonce]; found {
				delete(p.challenges, nonce) // Single-use anti-replay
				if now.Before(nonceExp) {
					if dk, decErr := base64.StdEncoding.DecodeString(pwRec.DerivedKeyB64); decErr == nil && len(dk) == PBKDF2KeyBytes {
						expectedProof := ComputeChallengeProof(dk, nonce, in.ClientID, in.CodeChallenge)
						if len(submittedProof) == len(expectedProof) &&
							subtle.ConstantTimeCompare([]byte(submittedProof), []byte(expectedProof)) == 1 {
							proofOK = true
						}
					}
				}
			}
		}

		if !proofOK {
			rec.PairingFailures++
			_ = p.audit.Log("oauth", "authorize", "denied_bad_pairing_password", map[string]any{
				"client_id": in.ClientID,
				"failures":  rec.PairingFailures,
			})
			if rec.PairingFailures >= MaxPairingFailures {
				rec.PairingExpiresAt = ""
				rec.PairingCodeSHA256 = ""
				rec.PairingFailures = 0
				_ = p.store.Save(rec)
				p.challenges = make(map[string]time.Time)
				return AuthorizeOutcome{}, domain.NewError("PAIRING_WINDOW_CLOSED", "Too many failed password attempts; run `tether oauth pair` on the local Mac to reopen.")
			}
			_ = p.store.Save(rec)
			freshNonce, nErr := p.issueChallengeNonceLocked(now, pairExp)
			if nErr != nil {
				return AuthorizeOutcome{}, nErr
			}
			remaining := MaxPairingFailures - rec.PairingFailures
			return AuthorizeOutcome{
				RenderForm:     true,
				IsRetryError:   true,
				ErrorMessage:   fmt.Sprintf("Incorrect pairing password (%d attempts remaining).", remaining),
				AuthMode:       "password",
				SaltB64:        pwRec.SaltB64,
				Iterations:     pwRec.Iterations,
				ChallengeNonce: freshNonce,
			}, nil
		}
	} else {
		normSubmitted := normalizePairingCode(in.SubmittedPairCode)
		if rec.PairingCodeSHA256 == "" || !constantTimeEqualDigest(normSubmitted, rec.PairingCodeSHA256) {
			rec.PairingFailures++
			if rec.PairingFailures >= MaxPairingFailures {
				rec.PairingExpiresAt = ""
				rec.PairingCodeSHA256 = ""
				rec.PairingFailures = 0
			}
			_ = p.store.Save(rec)
			_ = p.audit.Log("oauth", "authorize", "denied_bad_pairing_code", map[string]any{"client_id": in.ClientID})
			return AuthorizeOutcome{}, domain.NewError("INVALID_PAIRING_CODE", "Invalid one-time pairing code.")
		}
	}

	// Valid pairing authentication: consume pairing window and issue single-use 60s PKCE authorization code.
	rec.PairingExpiresAt = ""
	rec.PairingCodeSHA256 = ""
	rec.PairingFailures = 0
	if err := p.store.Save(rec); err != nil {
		return AuthorizeOutcome{}, err
	}
	p.challenges = make(map[string]time.Time)
	p.pruneExpiredAuthCodesLocked(now)

	authCode, err := randomBase64URL(32)
	if err != nil {
		return AuthorizeOutcome{}, err
	}
	p.authCodes[sha256Hex(authCode)] = authCodeLease{
		clientID:      rec.ClientID,
		redirectURI:   rec.RedirectURI,
		codeChallenge: in.CodeChallenge,
		expiresAt:     now.Add(AuthCodeTTL),
	}
	_ = p.audit.Log("oauth", "authorize", "code_issued", map[string]any{"client_id": rec.ClientID, "auth_mode": map[bool]string{true: "password", false: "code"}[hasPw]})

	target, err := url.Parse(in.RedirectURI)
	if err != nil {
		return AuthorizeOutcome{}, err
	}
	q := target.Query()
	q.Set("code", authCode)
	if in.State != "" {
		q.Set("state", in.State)
	}
	target.RawQuery = q.Encode()
	return AuthorizeOutcome{RedirectLocation: target.String()}, nil
}

// ExchangeToken processes `authorization_code` (PKCE S256) and `refresh_token` (stable non-rotating refresh token) grants.
func (p *Provider) ExchangeToken(clientID, clientSecret, grantType, rawCode, redirectURI, verifier, submittedRefresh string) (TokenPair, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	rec, exists, err := p.store.LoadReadOnly()
	if err != nil || !exists {
		return TokenPair{}, domain.NewError("INVALID_CLIENT", "client not registered")
	}

	idOK := subtle.ConstantTimeCompare([]byte(sha256Hex(clientID)), []byte(sha256Hex(rec.ClientID))) == 1
	secOK := constantTimeEqualDigest(clientSecret, rec.ClientSecretSHA256)
	if !idOK || !secOK {
		_ = p.audit.Log("oauth", "token", "denied_invalid_client", map[string]any{"client_id": clientID})
		return TokenPair{}, domain.NewError("INVALID_CLIENT", "invalid client credentials")
	}

	now := p.clock()
	p.pruneExpiredAuthCodesLocked(now)

	switch grantType {
	case "authorization_code":
		codeKey := sha256Hex(rawCode)
		lease, found := p.authCodes[codeKey]
		delete(p.authCodes, codeKey)

		if !found || !now.Before(lease.expiresAt) || redirectURI != lease.redirectURI {
			_ = p.audit.Log("oauth", "token_authorization_code", "denied_invalid_code", map[string]any{"client_id": rec.ClientID})
			return TokenPair{}, domain.NewError("INVALID_GRANT", "invalid or expired authorization code")
		}
		if !verifyPKCES256(verifier, lease.codeChallenge) {
			_ = p.audit.Log("oauth", "token_authorization_code", "denied_pkce_mismatch", map[string]any{"client_id": rec.ClientID})
			return TokenPair{}, domain.NewError("INVALID_GRANT", "PKCE S256 verification failed")
		}

		accessToken, err := randomBase64URL(32)
		if err != nil {
			return TokenPair{}, err
		}
		refreshToken, err := randomBase64URL(32)
		if err != nil {
			return TokenPair{}, err
		}

		rec.AccessTokens = append(pruneActiveAccessTokens(rec.AccessTokens, now), AccessTokenRecord{
			TokenSHA256: sha256Hex(accessToken),
			IssuedAt:    now.UTC().Format(time.RFC3339),
			ExpiresAt:   now.Add(AccessTokenTTL).UTC().Format(time.RFC3339),
		})
		rec.RefreshTokenSHA256 = sha256Hex(refreshToken)
		if err := p.store.Save(rec); err != nil {
			return TokenPair{}, err
		}

		_ = p.audit.Log("oauth", "token_authorization_code", "issued", map[string]any{"client_id": rec.ClientID})
		return TokenPair{
			AccessToken:  accessToken,
			TokenType:    "Bearer",
			ExpiresIn:    int(AccessTokenTTL.Seconds()),
			RefreshToken: refreshToken,
		}, nil

	case "refresh_token":
		if submittedRefresh == "" || rec.RefreshTokenSHA256 == "" || !constantTimeEqualDigest(submittedRefresh, rec.RefreshTokenSHA256) {
			_ = p.audit.Log("oauth", "token_refresh", "denied_invalid_refresh_token", map[string]any{"client_id": rec.ClientID})
			return TokenPair{}, domain.NewError("INVALID_TOKEN", "refresh token is invalid or revoked")
		}

		accessToken, err := randomBase64URL(32)
		if err != nil {
			return TokenPair{}, err
		}
		rec.AccessTokens = append(pruneActiveAccessTokens(rec.AccessTokens, now), AccessTokenRecord{
			TokenSHA256: sha256Hex(accessToken),
			IssuedAt:    now.UTC().Format(time.RFC3339),
			ExpiresAt:   now.Add(AccessTokenTTL).UTC().Format(time.RFC3339),
		})
		if err := p.store.Save(rec); err != nil {
			return TokenPair{}, err
		}

		_ = p.audit.Log("oauth", "token_refresh", "issued_stable_refresh", map[string]any{"client_id": rec.ClientID})
		return TokenPair{
			AccessToken:  accessToken,
			TokenType:    "Bearer",
			ExpiresIn:    int(AccessTokenTTL.Seconds()),
			RefreshToken: submittedRefresh,
		}, nil

	default:
		return TokenPair{}, domain.NewError("UNSUPPORTED_GRANT_TYPE", "supported grant_types: authorization_code, refresh_token")
	}
}

func parseActivePairingExpiry(raw string, now time.Time) (time.Time, bool) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, false
	}
	exp, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil || !now.Before(exp) {
		return time.Time{}, false
	}
	return exp, true
}

func (p *Provider) pruneExpiredAuthCodesLocked(now time.Time) {
	for k, v := range p.authCodes {
		if !now.Before(v.expiresAt) {
			delete(p.authCodes, k)
		}
	}
}

func buildErrorRedirect(redirectURI, state, errCode, desc string) string {
	target, err := url.Parse(redirectURI)
	if err != nil {
		return ""
	}
	q := target.Query()
	q.Set("error", errCode)
	q.Set("error_description", desc)
	if state != "" {
		q.Set("state", state)
	}
	target.RawQuery = q.Encode()
	return target.String()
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

func verifyPKCES256(verifier, expectedChallenge string) bool {
	if !pkceVerifierRe.MatchString(verifier) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(expectedChallenge)) == 1
}
