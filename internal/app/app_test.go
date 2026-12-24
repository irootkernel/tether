package app_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tether/internal/app"
	"tether/internal/cli"
	"tether/internal/room"
)

func shortAppHome(t *testing.T) string {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "tt-ap-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	return filepath.Join(base, "th")
}

func TestAppCompositionHooksAndRoomUDSAdapterInMemory(t *testing.T) {
	t.Parallel()

	home := shortAppHome(t)
	hooks, err := app.BuildDaemonHooks(home, cli.Version)
	if err != nil || hooks.RegisterUDS == nil || hooks.RegisterHTTP == nil {
		t.Fatalf("BuildDaemonHooks failed: hooks=%#v err=%v", hooks, err)
	}

	udsMux := http.NewServeMux()
	hooks.RegisterUDS(udsMux)

	// Open room via UDS adapter in-memory (zero real sockets).
	openRec := httptest.NewRecorder()
	udsMux.ServeHTTP(openRec, httptest.NewRequest(http.MethodPost, "/v1/room/open", strings.NewReader(`{"room":"unit-room","max_rounds":2,"topic":"clean-arch"}`)))
	if openRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/room/open failed: %d %s", openRec.Code, openRec.Body.String())
	}

	var env struct {
		OK   bool             `json:"ok"`
		Data room.RoomSummary `json:"data"`
	}
	if err := json.Unmarshal(openRec.Body.Bytes(), &env); err != nil || !env.OK || env.Data.Room != "unit-room" || env.Data.MaxTurns != 4 {
		t.Fatalf("unexpected /v1/room/open payload: %s (err=%v)", openRec.Body.String(), err)
	}

	// Verify app.RunWithEnv forwards CLI commands cleanly.
	var out, errBuf bytes.Buffer
	code := app.RunWithEnv([]string{"version"}, &out, &errBuf, func(string) string { return "" }, nil)
	if code != 0 || !strings.Contains(out.String(), "tether v0.1.0") {
		t.Fatalf("app.RunWithEnv version failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}
