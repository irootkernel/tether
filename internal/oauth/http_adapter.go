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
		ChallengeNonce:      r.FormValue("challenge_nonce"),
		PairingProof:        r.FormValue("pairing_proof"),
	}

	wantsJSON := r.Method == http.MethodPost && strings.Contains(r.Header.Get("Accept"), "application/json")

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
		_ = tide.WriteJSON(w, map[string]any{
			"error":             "server_error",
			"error_description": "internal authorization error",
		})
		return
	}

	if outcome.RenderForm {
		if wantsJSON && outcome.IsRetryError {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_ = tide.WriteJSON(w, map[string]any{
				"ok":              false,
				"retry":           true,
				"error_message":   outcome.ErrorMessage,
				"challenge_nonce": outcome.ChallengeNonce,
				"salt_b64":        outcome.SaltB64,
				"iterations":      outcome.Iterations,
			})
			return
		}
		if outcome.AuthMode == "password" {
			renderPasswordChallengeForm(w, in, outcome)
			return
		}
		// Omit `form-action 'self'` so browsers (Chromium/WebKit) never block the 302 redirect to the OAuth client's external redirect_uri.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if outcome.IsRetryError {
			w.WriteHeader(http.StatusForbidden)
		}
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
	if wantsJSON {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = tide.WriteJSON(w, map[string]any{
			"ok":          true,
			"redirect_to": outcome.RedirectLocation,
		})
		return
	}
	http.Redirect(w, r, outcome.RedirectLocation, http.StatusFound)
}

func renderPasswordChallengeForm(w http.ResponseWriter, in AuthorizeInput, outcome AuthorizeOutcome) {
	cspNonce, err := randomHex(16)
	if err != nil {
		cspNonce = "tetherfallbacknonce"
	}
	// Do NOT set `form-action 'self'`: in Chromium and Safari/WebKit, `form-action 'self'` blocks 302 redirects
	// from `/oauth/authorize` to external OAuth callback origins (freezing the page on "Verifying...").
	// `connect-src 'self'` allows same-origin fetch() proof verification followed by clean top-level navigation.
	w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-%s'; connect-src 'self'", cspNonce))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if outcome.IsRetryError {
		w.WriteHeader(http.StatusForbidden)
	}

	errBanner := ""
	if outcome.ErrorMessage != "" {
		errBanner = fmt.Sprintf(`<div id="err-box" style="background:#fee2e2;color:#991b1b;padding:10px 14px;border-radius:8px;margin-bottom:16px;font-size:14px;">%s</div>`, html.EscapeString(outcome.ErrorMessage))
	} else {
		errBanner = `<div id="err-box" style="display:none;background:#fee2e2;color:#991b1b;padding:10px 14px;border-radius:8px;margin-bottom:16px;font-size:14px;"></div>`
	}

	_, _ = fmt.Fprintf(w, `<!doctype html>
<html>
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>Tether OAuth Pairing</title>
  <style>
    body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; max-width: 440px; margin: 56px auto; padding: 0 20px; color: #111827; }
    h1 { font-size: 20px; margin-bottom: 8px; }
    p { font-size: 14px; color: #4b5563; line-height: 1.5; margin-bottom: 18px; }
    label { display: block; font-size: 13px; font-weight: 600; margin-bottom: 6px; }
    input[type="password"] { width: 100%%; box-sizing: border-box; padding: 10px 12px; font-size: 15px; border: 1px solid #d1d5db; border-radius: 8px; margin-bottom: 16px; }
    button { width: 100%%; padding: 10px 16px; font-size: 15px; font-weight: 600; color: #fff; background: #111827; border: 0; border-radius: 8px; cursor: pointer; }
    button:disabled { opacity: 0.6; cursor: default; }
    .hint { font-size: 12px; color: #6b7280; margin-top: 12px; }
    #ok-box { display: none; background: #dcfce7; color: #166534; padding: 10px 14px; border-radius: 8px; margin-bottom: 16px; font-size: 14px; }
    #ok-box a { color: #166534; font-weight: 600; }
  </style>
</head>
<body>
  <h1>Authorize Tether MCP Connection</h1>
  <p>Enter your Tether pairing password configured during <code>tether init</code>. Your password is hashed locally in the browser via WebCrypto (<code>PBKDF2-HMAC-SHA256</code>) and never sent in plaintext.</p>
  %s
  <div id="ok-box">Approved. Redirecting to OAuth client... <a id="fallback-link" href="#">Continue</a></div>
  <form id="pair-form" method="post" action="/oauth/authorize" data-salt="%s" data-iter="%d" data-nonce="%s">
    <input type="hidden" id="response_type" name="response_type" value="%s">
    <input type="hidden" id="client_id" name="client_id" value="%s">
    <input type="hidden" id="redirect_uri" name="redirect_uri" value="%s">
    <input type="hidden" id="code_challenge" name="code_challenge" value="%s">
    <input type="hidden" id="code_challenge_method" name="code_challenge_method" value="%s">
    <input type="hidden" id="state" name="state" value="%s">
    <input type="hidden" id="challenge_nonce" name="challenge_nonce" value="%s">
    <input type="hidden" id="pairing_proof" name="pairing_proof" value="">
    <label for="pw-input">Pairing Password</label>
    <input id="pw-input" type="password" autocomplete="current-password" required autofocus>
    <button id="submit-btn" type="submit">Connect</button>
  </form>
  <div class="hint">End-to-end TLS + single-use HMAC-SHA256 challenge proof</div>
  <script nonce="%s">
  (function() {
    var form = document.getElementById("pair-form");
    var pwInput = document.getElementById("pw-input");
    var nonceInput = document.getElementById("challenge_nonce");
    var proofInput = document.getElementById("pairing_proof");
    var btn = document.getElementById("submit-btn");
    var errBox = document.getElementById("err-box");
    var okBox = document.getElementById("ok-box");
    var fallbackLink = document.getElementById("fallback-link");

    function showError(msg) {
      btn.disabled = false;
      btn.textContent = "Connect";
      errBox.style.display = "block";
      errBox.textContent = msg;
    }

    function b64ToBytes(b64) {
      var bin = atob(b64);
      var out = new Uint8Array(bin.length);
      for (var i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
      return out;
    }
    function bytesToB64(buf) {
      var bytes = new Uint8Array(buf);
      var bin = "";
      for (var i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
      return btoa(bin);
    }

    form.addEventListener("submit", async function(ev) {
      ev.preventDefault();
      errBox.style.display = "none";
      if (!window.crypto || !window.crypto.subtle) {
        showError("WebCrypto requires an HTTPS or localhost secure context.");
        return;
      }
      var pw = pwInput.value;
      if (!pw) return;
      btn.disabled = true;
      btn.textContent = "Verifying...";
      try {
        var enc = new TextEncoder();
        var salt = b64ToBytes(form.getAttribute("data-salt"));
        var iter = parseInt(form.getAttribute("data-iter"), 10) || 210000;
        var nonce = form.getAttribute("data-nonce");
        var clientId = document.getElementById("client_id").value;
        var challenge = document.getElementById("code_challenge").value;

        var baseKey = await window.crypto.subtle.importKey("raw", enc.encode(pw), "PBKDF2", false, ["deriveBits"]);
        var dkBits = await window.crypto.subtle.deriveBits({ name: "PBKDF2", salt: salt, iterations: iter, hash: "SHA-256" }, baseKey, 256);
        var macKey = await window.crypto.subtle.importKey("raw", dkBits, { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
        var msg = enc.encode(nonce + ":" + clientId + ":" + challenge);
        var sig = await window.crypto.subtle.sign("HMAC", macKey, msg);
        var proof = bytesToB64(sig);

        proofInput.value = proof;
        pwInput.value = "";

        var params = new URLSearchParams();
        params.set("response_type", document.getElementById("response_type").value);
        params.set("client_id", clientId);
        params.set("redirect_uri", document.getElementById("redirect_uri").value);
        params.set("code_challenge", challenge);
        params.set("code_challenge_method", document.getElementById("code_challenge_method").value);
        params.set("state", document.getElementById("state").value);
        params.set("challenge_nonce", nonce);
        params.set("pairing_proof", proof);

        var ctrl = typeof AbortController !== "undefined" ? new AbortController() : null;
        var timer = ctrl ? setTimeout(function() { ctrl.abort(); }, 15000) : null;
        var resp;
        try {
          resp = await fetch("/oauth/authorize", {
            method: "POST",
            headers: {
              "Content-Type": "application/x-www-form-urlencoded",
              "Accept": "application/json"
            },
            body: params.toString(),
            credentials: "same-origin",
            signal: ctrl ? ctrl.signal : undefined
          });
        } finally {
          if (timer) clearTimeout(timer);
        }

        var data = await resp.json();
        if (resp.ok && data && data.redirect_to) {
          btn.textContent = "Redirecting...";
          fallbackLink.href = data.redirect_to;
          okBox.style.display = "block";
          window.location.replace(data.redirect_to);
          return;
        }
        if (data && data.retry) {
          if (data.challenge_nonce) {
            form.setAttribute("data-nonce", data.challenge_nonce);
            nonceInput.value = data.challenge_nonce;
          }
          if (data.salt_b64) {
            form.setAttribute("data-salt", data.salt_b64);
          }
          showError(data.error_message || "Incorrect pairing password.");
          pwInput.focus();
          return;
        }
        showError((data && (data.error_description || data.error_message || data.error)) || ("Authorization failed (HTTP " + resp.status + ")."));
      } catch (e) {
        showError("Verification failed: " + (e && e.name === "AbortError" ? "Request timed out after 15s." : e));
      }
    });
  })();
  </script>
</body>
</html>`,
		errBanner,
		html.EscapeString(outcome.SaltB64),
		outcome.Iterations,
		html.EscapeString(outcome.ChallengeNonce),
		html.EscapeString(in.ResponseType),
		html.EscapeString(in.ClientID),
		html.EscapeString(in.RedirectURI),
		html.EscapeString(in.CodeChallenge),
		html.EscapeString(in.CodeChallengeMethod),
		html.EscapeString(in.State),
		html.EscapeString(outcome.ChallengeNonce),
		html.EscapeString(cspNonce),
	)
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
