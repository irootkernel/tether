package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/oauth"
	"tether/internal/tide"
)

func runOAuth(args []string, jsonMode bool, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	var (
		action      string
		redirectURI string
		ttlSec      = oauth.MaxPairingWindowSec
		hasTTL      bool
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--redirect-uri":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--redirect-uri requires a callback URI argument")
			}
			i++
			redirectURI = args[i]
		case strings.HasPrefix(tok, "--redirect-uri="):
			redirectURI = strings.TrimPrefix(tok, "--redirect-uri=")
		case tok == "--ttl-sec":
			if i+1 >= len(args) {
				return usageError(stdout, stderr, jsonMode, "--ttl-sec requires an integer between 1 and 300")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > oauth.MaxPairingWindowSec {
				return usageError(stdout, stderr, jsonMode, "--ttl-sec must be an integer between 1 and 300")
			}
			ttlSec = n
			hasTTL = true
		case strings.HasPrefix(tok, "--ttl-sec="):
			n, err := strconv.Atoi(strings.TrimPrefix(tok, "--ttl-sec="))
			if err != nil || n < 1 || n > oauth.MaxPairingWindowSec {
				return usageError(stdout, stderr, jsonMode, "--ttl-sec must be an integer between 1 and 300")
			}
			ttlSec = n
			hasTTL = true
		case strings.HasPrefix(tok, "-"):
			return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unsupported flag %q for oauth", tok))
		default:
			if action != "" {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unexpected extra argument %q for oauth", tok))
			}
			action = tok
		}
	}

	if action == "" {
		return usageError(stdout, stderr, jsonMode, "expected oauth action: init-client, pair, status, or revoke")
	}
	if redirectURI != "" && action != "init-client" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--redirect-uri is only valid with `oauth init-client` (got %q)", action))
	}
	if hasTTL && action != "pair" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--ttl-sec is only valid with `oauth pair` (got %q)", action))
	}

	switch action {
	case "init-client", "pair", "status", "revoke":
	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown oauth action %q (expected init-client, pair, status, or revoke)", action))
	}

	if action == "init-client" {
		if strings.TrimSpace(redirectURI) == "" {
			return usageError(stdout, stderr, jsonMode, "`oauth init-client` requires --redirect-uri <uri>")
		}
		if err := oauth.ValidateRedirectURI(redirectURI); err != nil {
			return usageError(stdout, stderr, jsonMode, err.Error())
		}
	}

	home, err := config.ResolveHome(getenv, userHomeDir)
	if err != nil {
		return runtimeError(stdout, stderr, jsonMode, "HOME_RESOLUTION_FAILED", err.Error())
	}

	daemonUp := probeDaemonRunningReadOnly(home)
	sockPath := config.SocketPath(home)

	switch action {
	case "init-client":
		var res oauth.InitClientResult
		if daemonUp {
			if err := callUDSJSON(sockPath, http.MethodPost, "/v1/oauth/init-client", map[string]any{"redirect_uri": redirectURI}, &res); err != nil {
				return runtimeError(stdout, stderr, jsonMode, "OAUTH_INIT_CLIENT_FAILED", err.Error())
			}
		} else {
			var initErr error
			res, initErr = oauth.InitClientFile(home, redirectURI, time.Now())
			if initErr != nil {
				return runtimeError(stdout, stderr, jsonMode, "OAUTH_INIT_CLIENT_FAILED", initErr.Error())
			}
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, res)
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "Initialized Tether single-owner OAuth client:\n  Client ID:     %s\n  Client Secret: %s\n  Redirect URI:  %s\n", res.ClientID, res.ClientSecret, res.RedirectURI)
		return 0

	case "pair":
		if !daemonUp {
			return runtimeError(stdout, stderr, jsonMode, "DAEMON_NOT_RUNNING", "tether daemon is stopped; start it with `tether daemon start` before opening a pairing window")
		}
		var res oauth.PairWindowResult
		if err := callUDSJSON(sockPath, http.MethodPost, "/v1/oauth/pair", map[string]any{"ttl_seconds": ttlSec}, &res); err != nil {
			return runtimeError(stdout, stderr, jsonMode, "OAUTH_PAIR_FAILED", err.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, res)
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "Opened %ds OAuth pairing window (expires %s):\n  Client ID:    %s\n  Pairing Code: %s\n", res.TTLSeconds, res.ExpiresAt, res.ClientID, res.PairingCode)
		return 0

	case "status":
		var st oauth.StatusReport
		if daemonUp {
			if err := callUDSJSON(sockPath, http.MethodGet, "/v1/oauth/status", nil, &st); err != nil {
				return runtimeError(stdout, stderr, jsonMode, "OAUTH_STATUS_FAILED", err.Error())
			}
		} else {
			var stErr error
			st, stErr = oauth.ReadStatusReadOnly(home, time.Now())
			if stErr != nil {
				return runtimeError(stdout, stderr, jsonMode, "OAUTH_STATUS_FAILED", stErr.Error())
			}
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, st)
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "tether oauth: configured=%t pairing_window=%s active_access_tokens=%d has_refresh_token=%t\n",
			st.ClientConfigured, st.PairingWindow, st.ActiveAccessTokens, st.HasRefreshToken)
		return 0

	case "revoke":
		if daemonUp {
			var data map[string]any
			if err := callUDSJSON(sockPath, http.MethodPost, "/v1/oauth/revoke", map[string]any{}, &data); err != nil {
				return runtimeError(stdout, stderr, jsonMode, "OAUTH_REVOKE_FAILED", err.Error())
			}
			if jsonMode {
				_ = tide.WriteEnvelopeOK(stdout, data)
				return 0
			}
		} else {
			revoked, revErr := oauth.RevokeTokensFile(home, time.Now())
			if revErr != nil {
				return runtimeError(stdout, stderr, jsonMode, "OAUTH_REVOKE_FAILED", revErr.Error())
			}
			if jsonMode {
				_ = tide.WriteEnvelopeOK(stdout, map[string]any{
					"revoked":        revoked,
					"pairing_window": "closed",
				})
				return 0
			}
		}
		_, _ = io.WriteString(stdout, "revoked all OAuth access and refresh tokens\n")
		return 0

	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown oauth action %q", action))
	}
}

func callUDSJSON(sockPath, method, path string, reqPayload any, outData any) error {
	return callUDSJSONWithTimeout(sockPath, method, path, reqPayload, outData, 5*time.Second)
}

func callUDSJSONWithTimeout(sockPath, method, path string, reqPayload any, outData any, timeout time.Duration) error {
	var bodyReader io.Reader
	if reqPayload != nil {
		raw, err := json.Marshal(reqPayload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, "http://unix"+path, bodyReader)
	if err != nil {
		return err
	}
	if reqPayload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := daemon.NewUDSHTTPClient(sockPath, timeout)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	var env struct {
		OK    bool              `json:"ok"`
		Data  json.RawMessage   `json:"data"`
		Error *tide.ErrorDetail `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("invalid UDS daemon response (HTTP %d): %w", resp.StatusCode, err)
	}
	if !env.OK {
		if env.Error != nil && env.Error.Message != "" {
			return fmt.Errorf("%s: %s", env.Error.Code, env.Error.Message)
		}
		return fmt.Errorf("daemon returned HTTP %d", resp.StatusCode)
	}
	if outData != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, outData); err != nil {
			return err
		}
	}
	return nil
}
