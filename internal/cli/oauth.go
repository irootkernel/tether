package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/daemon"
	"tether/internal/oauth"
	"tether/internal/tide"
)

func promptPairingPasswordInteractive(ed *InteractiveEditor, out io.Writer) (string, error) {
	for {
		pw1, err := ed.ReadPassword("  OAuth pairing password (min 12 chars: A-Z, a-z, 0-9, special): ")
		if err != nil {
			return "", err
		}
		if vErr := oauth.ValidatePairingPassword(pw1); vErr != nil {
			_, _ = fmt.Fprintf(out, "  ! %v\n", vErr)
			continue
		}
		pw2, err := ed.ReadPassword("  Confirm OAuth pairing password: ")
		if err != nil {
			return "", err
		}
		if pw1 != pw2 {
			_, _ = io.WriteString(out, "  ! Passwords did not match; please try again.\n")
			continue
		}
		return pw1, nil
	}
}

func runOAuth(args []string, jsonMode bool, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string, userHomeDir func() (string, error)) int {
	var (
		action        string
		redirectURI   string
		ttlSec        = oauth.DefaultPairingWindowSec
		hasTTL        bool
		passwordStdin bool
	)

	for i := 0; i < len(args); i++ {
		tok := args[i]
		switch {
		case tok == "--json":
			jsonMode = true
		case tok == "--password-stdin":
			passwordStdin = true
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
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--ttl-sec requires an integer between 1 and %d", oauth.MaxPairingWindowSec))
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > oauth.MaxPairingWindowSec {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--ttl-sec must be an integer between 1 and %d", oauth.MaxPairingWindowSec))
			}
			ttlSec = n
			hasTTL = true
		case strings.HasPrefix(tok, "--ttl-sec="):
			n, err := strconv.Atoi(strings.TrimPrefix(tok, "--ttl-sec="))
			if err != nil || n < 1 || n > oauth.MaxPairingWindowSec {
				return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--ttl-sec must be an integer between 1 and %d", oauth.MaxPairingWindowSec))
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
		return usageError(stdout, stderr, jsonMode, "expected oauth action: init-client, set-password, pair, status, or revoke")
	}
	if redirectURI != "" && action != "init-client" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--redirect-uri is only valid with `oauth init-client` (got %q)", action))
	}
	if hasTTL && action != "pair" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--ttl-sec is only valid with `oauth pair` (got %q)", action))
	}
	if passwordStdin && action != "set-password" {
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("--password-stdin is only valid with `oauth set-password` (got %q)", action))
	}

	switch action {
	case "init-client", "set-password", "pair", "status", "revoke":
	default:
		return usageError(stdout, stderr, jsonMode, fmt.Sprintf("unknown oauth action %q (expected init-client, set-password, pair, status, or revoke)", action))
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

	daemonUp := daemon.ProbeControlPlaneRunningReadOnly(home)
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

	case "set-password":
		var chosenPw string
		if passwordStdin {
			if stdin == nil {
				return usageError(stdout, stderr, jsonMode, "--password-stdin requires non-empty stdin")
			}
			line, rErr := bufio.NewReader(stdin).ReadString('\n')
			if rErr != nil && !errors.Is(rErr, io.EOF) {
				return runtimeError(stdout, stderr, jsonMode, "OAUTH_PASSWORD_FAILED", rErr.Error())
			}
			chosenPw = strings.TrimRight(line, "\r\n")
			if vErr := oauth.ValidatePairingPassword(chosenPw); vErr != nil {
				return usageError(stdout, stderr, jsonMode, vErr.Error())
			}
		} else {
			if jsonMode {
				return usageError(stdout, stderr, true, "`tether oauth set-password --json` requires --password-stdin")
			}
			rawMode := false
			isTTY := getenv("TETHER_INIT_ASSUME_TTY") == "1" || getenv("TETHER_INIT_RAW_MODE") == "1"
			var restoreTTY func()
			if f, ok := stdin.(*os.File); ok && isTerminalFile(f) {
				isTTY = true
				if restore, mErr := makeRawFile(f); mErr == nil {
					rawMode = true
					restoreTTY = restore
				}
			} else if getenv("TETHER_INIT_RAW_MODE") == "1" {
				rawMode = true
			}
			if restoreTTY != nil {
				defer restoreTTY()
			}
			if !isTTY {
				return usageError(stdout, stderr, false, "interactive TTY required for `tether oauth set-password` (or pass --password-stdin)")
			}
			ed := NewInteractiveEditor(stdin, stdout, rawMode, "")
			pw, pErr := promptPairingPasswordInteractive(ed, stdout)
			if pErr != nil {
				if errors.Is(pErr, ErrInitAborted) {
					_, _ = io.WriteString(stderr, "tether: set-password cancelled\n")
					return 1
				}
				return runtimeError(stdout, stderr, false, "OAUTH_PASSWORD_FAILED", pErr.Error())
			}
			chosenPw = pw
		}

		rec, saveErr := oauth.SavePairingPassword(home, chosenPw, time.Now())
		if saveErr != nil {
			return runtimeError(stdout, stderr, jsonMode, "OAUTH_PASSWORD_FAILED", saveErr.Error())
		}
		if jsonMode {
			_ = tide.WriteEnvelopeOK(stdout, map[string]any{
				"password_configured": true,
				"kdf":                 rec.KDF,
				"iterations":          rec.Iterations,
				"password_file":       config.OAuthPasswordPath(home),
				"updated_at":          rec.UpdatedAt,
			})
			return 0
		}
		_, _ = fmt.Fprintf(stdout, "saved OAuth pairing password verifier (%s, %d iterations) to %s (mode 0600)\n", rec.KDF, rec.Iterations, config.OAuthPasswordPath(home))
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
		expDisplay := res.ExpiresAtLocal
		if expDisplay == "" {
			expDisplay = res.ExpiresAt
		}
		if res.AuthMode == "password" {
			_, _ = fmt.Fprintf(stdout, "Opened %ds OAuth pairing window (expires %s):\n  Client ID: %s\n  Auth Mode: password (enter your Tether pairing password in the browser prompt)\n", res.TTLSeconds, expDisplay, res.ClientID)
		} else {
			_, _ = fmt.Fprintf(stdout, "Opened %ds OAuth pairing window (expires %s):\n  Client ID:    %s\n  Pairing Code: %s\n", res.TTLSeconds, expDisplay, res.ClientID, res.PairingCode)
		}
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
		extraExp := ""
		if st.PairingWindow == "open" && st.PairingExpiresAtLocal != "" {
			extraExp = " expires=" + st.PairingExpiresAtLocal
		}
		_, _ = fmt.Fprintf(stdout, "tether oauth: configured=%t password_configured=%t pairing_window=%s%s active_access_tokens=%d has_refresh_token=%t\n",
			st.ClientConfigured, st.PasswordConfigured, st.PairingWindow, extraExp, st.ActiveAccessTokens, st.HasRefreshToken)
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
	reqAddr := "http" + "://unix" + path
	req, err := http.NewRequest(method, reqAddr, bodyReader)
	if err != nil {
		return err
	}
	if reqPayload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := daemon.NewControlPlaneHTTPClient(sockPath, timeout)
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
