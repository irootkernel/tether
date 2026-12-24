package oauth

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/tide"
)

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

	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := r.ParseForm(); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = tide.WriteJSON(w, map[string]any{"error": "invalid_request", "error_description": "malformed authorize parameters"})
		return
	}

	in := AuthorizeInput{
		Method:              r.Method,
		ResponseType:        r.FormValue("response_type"),
		ClientID:            r.FormValue("client_id"),
		RedirectURI:         r.FormValue("redirect_uri"),
		CodeChallenge:       r.FormValue("code_challenge"),
		CodeChallengeMethod: r.FormValue("code_challenge_method"),
		State:               r.FormValue("state"),
		SubmittedPairCode:   r.FormValue("pairing_code"),
	}

	outcome, err := p.Authorize(in)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		if derr, ok := domain.AsError(err); ok {
			switch derr.Code {
			case "PAIRING_WINDOW_CLOSED", "INVALID_PAIRING_CODE":
				w.WriteHeader(http.StatusForbidden)
				_ = tide.WriteJSON(w, map[string]any{
					"error":             "access_denied",
					"error_code":        derr.Code,
					"error_description": derr.Message,
				})
				return
			case "CLIENT_NOT_CONFIGURED":
				w.WriteHeader(http.StatusForbidden)
				_ = tide.WriteJSON(w, map[string]any{
					"error":             "unauthorized_client",
					"error_code":        derr.Code,
					"error_description": derr.Message,
				})
				return
			case "INVALID_CLIENT_OR_REDIRECT":
				w.WriteHeader(http.StatusBadRequest)
				_ = tide.WriteJSON(w, map[string]any{
					"error":             "invalid_request",
					"error_description": derr.Message,
				})
				return
			}
		}
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	if outcome.RenderForm {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>Tether OAuth Pairing</title></head><body><h1>Authorize Tether MCP Connection</h1><p>Enter the one-time pairing code displayed by <code>tether oauth pair</code> in your Mac terminal.</p><form method="post" action="/oauth/authorize"><input type="hidden" name="response_type" value="%s"><input type="hidden" name="client_id" value="%s"><input type="hidden" name="redirect_uri" value="%s"><input type="hidden" name="code_challenge" value="%s"><input type="hidden" name="code_challenge_method" value="%s"><input type="hidden" name="state" value="%s"><label>Pairing Code: <input type="password" name="pairing_code" autocomplete="off" required autofocus></label> <button type="submit">Connect</button></form></body></html>`,
			html.EscapeString(in.ResponseType),
			html.EscapeString(in.ClientID),
			html.EscapeString(in.RedirectURI),
			html.EscapeString(in.CodeChallenge),
			html.EscapeString(in.CodeChallengeMethod),
			html.EscapeString(in.State),
		)
		return
	}

	if outcome.RedirectLocation == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, outcome.RedirectLocation, http.StatusFound)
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

	pair, err := p.ExchangeToken(
		clientID,
		clientSecret,
		r.PostFormValue("grant_type"),
		r.PostFormValue("code"),
		r.PostFormValue("redirect_uri"),
		r.PostFormValue("code_verifier"),
		r.PostFormValue("refresh_token"),
	)
	if err != nil {
		if derr, isDom := domain.AsError(err); isDom {
			switch derr.Code {
			case "INVALID_CLIENT":
				w.Header().Set("WWW-Authenticate", `Basic realm="tether"`)
				w.WriteHeader(http.StatusUnauthorized)
				_ = tide.WriteJSON(w, map[string]any{"error": "invalid_client", "error_description": derr.Message})
				return
			case "INVALID_GRANT":
				w.WriteHeader(http.StatusBadRequest)
				_ = tide.WriteJSON(w, map[string]any{"error": "invalid_grant", "error_description": derr.Message})
				return
			case "INVALID_TOKEN":
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				w.WriteHeader(http.StatusUnauthorized)
				_ = tide.WriteJSON(w, map[string]any{"error": "invalid_token", "error_description": derr.Message})
				return
			case "UNSUPPORTED_GRANT_TYPE":
				w.WriteHeader(http.StatusBadRequest)
				_ = tide.WriteJSON(w, map[string]any{"error": "unsupported_grant_type", "error_description": derr.Message})
				return
			}
		}
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	_ = tide.WriteJSON(w, pair)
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
