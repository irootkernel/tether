package herdr

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"tether/internal/domain"
)

const (
	defaultAirlockTimeout   = 200 * time.Millisecond
	maxAirlockResponseSize  = 64 * 1024
	airlockEnvelopeSchemaV1 = "airlock.envelope/v1"
)

type airlockPaneStatusEnvelope struct {
	Schema string `json:"schema"`
	OK     bool   `json:"ok"`
	Data   struct {
		Pane struct {
			Takeover struct {
				Locked bool `json:"locked"`
			} `json:"takeover"`
		} `json:"pane"`
	} `json:"data"`
}

// AirlockChecker performs an optional read-only advisory takeover check against airlock.sock.
// Absence, errors, non-200 responses, and timeouts must return nil ("Absence Never Blocks").
type AirlockChecker func(ctx context.Context, session, targetAddr string, getenv func(string) string) error

// CheckAirlockTakeoverLock queries GET /api/v1/panes/core:<session>:<addr> on airlock.sock.
// It returns TAKEOVER_LOCKED only on HTTP 200 with a valid airlock.envelope/v1 response
// where ok == true and data.pane.takeover.locked == true.
func CheckAirlockTakeoverLock(ctx context.Context, session, targetAddr string, getenv func(string) string) error {
	if getenv == nil {
		getenv = os.Getenv
	}
	if ctx == nil {
		ctx = context.Background()
	}

	sockPath := resolveAirlockSocket(getenv)
	if !isUsableAirlockEndpoint(sockPath) {
		return nil
	}

	effSess := firstNonEmpty(session, getenv("HC_SESSION"), DefaultSessionName)
	paneID := "core:" + effSess + ":" + targetAddr
	reqURL := "http://unix/api/v1/panes/" + url.PathEscape(paneID)

	reqCtx, cancel := context.WithTimeout(ctx, defaultAirlockTimeout)
	defer cancel()

	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, _, _ string) (net.Conn, error) {
			return dialAirlockIPC(dialCtx, sockPath)
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   defaultAirlockTimeout,
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAirlockResponseSize))
	if err != nil {
		return nil
	}
	var payload airlockPaneStatusEnvelope
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil
	}
	if payload.Schema == airlockEnvelopeSchemaV1 && payload.OK && payload.Data.Pane.Takeover.Locked {
		return domain.NewError("TAKEOVER_LOCKED", fmt.Sprintf("herdr-core terminal %q (%s) is locked by Airlock takeover", targetAddr, paneID))
	}
	return nil
}
