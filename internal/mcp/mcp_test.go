package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"tether/internal/config"
	"tether/internal/mcp"
	"tether/internal/workspace"
)

func TestBearerAuthInitializeRevisionsAndExact12ToolCatalog(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer("0.1.0", func(h string) bool {
		return h == "Bearer valid-secret-token"
	}, nil)

	srv.RegisterTool("workspace_list", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{"roots": []string{"/tmp/demo"}}, nil
	})

	// 1. Unauthenticated call returns 401 + WWW-Authenticate: Bearer.
	unauthRec := httptest.NewRecorder()
	srv.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)))
	if unauthRec.Code != http.StatusUnauthorized || !strings.HasPrefix(unauthRec.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("expected 401 with WWW-Authenticate: Bearer, got %d (%q)", unauthRec.Code, unauthRec.Header().Get("WWW-Authenticate"))
	}

	// 2. Both 2025-06-18 and 2025-11-25 protocol revisions negotiate cleanly.
	for _, rev := range []string{mcp.Protocol20250618, mcp.Protocol20251125} {
		body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"` + rev + `","capabilities":{},"clientInfo":{"name":"gemini","version":"1.0"}}}`
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer valid-secret-token")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("initialize %s failed: %d %s", rev, rec.Code, rec.Body.String())
		}
		var resp struct {
			Result struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Result.ProtocolVersion != rev {
			t.Fatalf("initialize %s version mismatch: %s (err=%v)", rev, rec.Body.String(), err)
		}
	}

	// 3. Notifications return 202 Accepted with empty body.
	notifReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	notifReq.Header.Set("Authorization", "Bearer valid-secret-token")
	notifRec := httptest.NewRecorder()
	srv.ServeHTTP(notifRec, notifReq)
	if notifRec.Code != http.StatusAccepted || notifRec.Body.Len() != 0 {
		t.Fatalf("expected 202 empty body for notification, got %d %q", notifRec.Code, notifRec.Body.String())
	}

	// 4. tools/list publishes the exact 12 tools with normative readOnlyHint and destructiveHint values.
	listReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":"list-1","method":"tools/list"}`))
	listReq.Header.Set("Authorization", "Bearer valid-secret-token")
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("tools/list failed: %d %s", listRec.Code, listRec.Body.String())
	}

	var listResp struct {
		Result struct {
			Tools []mcp.ToolDefinition `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}

	type wantHint struct {
		name        string
		readOnly    bool
		destructive bool
	}
	expected := []wantHint{
		{"workspace_list", true, false},
		{"fs_read", true, false},
		{"fs_edit", false, false},
		{"term_exec", false, true},
		{"herdr_list", true, false},
		{"herdr_open", false, false},
		{"herdr_read", true, false},
		{"herdr_send", false, false},
		{"herdr_close", false, true},
		{"aquarium_load", true, false},
		{"room_turn", true, false},
		{"room_wait", true, false},
	}

	if len(listResp.Result.Tools) != len(expected) {
		t.Fatalf("expected exact 12 tools, got %d", len(listResp.Result.Tools))
	}
	var gotHints []wantHint
	for _, tool := range listResp.Result.Tools {
		gotHints = append(gotHints, wantHint{
			name:        tool.Name,
			readOnly:    tool.Annotations.ReadOnlyHint,
			destructive: tool.Annotations.DestructiveHint,
		})
	}
	if !reflect.DeepEqual(gotHints, expected) {
		t.Fatalf("tool catalog / annotations mismatch:\n got: %#v\nwant: %#v", gotHints, expected)
	}
	for _, tool := range listResp.Result.Tools {
		if strings.HasPrefix(tool.Name, "herdr_") {
			props, _ := tool.InputSchema["properties"].(map[string]any)
			if _, ok := props["session"]; !ok {
				t.Fatalf("expected %s inputSchema to expose optional session parameter: %#v", tool.Name, tool.InputSchema)
			}
			if tool.Name == "herdr_list" {
				rtProp, _ := props["runtime"].(map[string]any)
				enumSlice, _ := rtProp["enum"].([]any)
				if len(enumSlice) != 3 || enumSlice[0] != "all" {
					t.Fatalf("expected herdr_list runtime enum [all, tui, core], got %#v", rtProp)
				}
			}
		}
	}

	// 5. tools/call executes wired handler and rejects unknown tools / malformed JSON-RPC.
	callReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"workspace_list","arguments":{}}}`))
	callReq.Header.Set("Authorization", "Bearer valid-secret-token")
	callRec := httptest.NewRecorder()
	srv.ServeHTTP(callRec, callReq)
	if callRec.Code != http.StatusOK || !strings.Contains(callRec.Body.String(), `"/tmp/demo"`) {
		t.Fatalf("tools/call workspace_list failed: %d %s", callRec.Code, callRec.Body.String())
	}

	badToolReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"nonexistent_tool"}}`))
	badToolReq.Header.Set("Authorization", "Bearer valid-secret-token")
	badToolRec := httptest.NewRecorder()
	srv.ServeHTTP(badToolRec, badToolReq)
	if !strings.Contains(badToolRec.Body.String(), `"-32602"`) && !strings.Contains(badToolRec.Body.String(), `-32602`) {
		t.Fatalf("expected -32602 for unknown tool, got %s", badToolRec.Body.String())
	}
}

func TestRegisterDomainToolsSerializesDomainErrorsIntoMCPStructuredContent(t *testing.T) {
	t.Parallel()

	srv := mcp.NewServer("0.1.0", func(h string) bool { return h == "Bearer ok" }, nil)
	ws := workspace.NewManager(func() (config.Config, error) { return config.Default(), nil }, nil, nil)
	mcp.RegisterDomainTools(srv, ws, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"workspace_list","arguments":{}}}`))
	req.Header.Set("Authorization", "Bearer ok")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200 JSON-RPC tool error envelope, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"isError":true`) || !strings.Contains(rec.Body.String(), `"WORKSPACE_NOT_CONFIGURED"`) {
		t.Fatalf("expected domain.Error serialized into structuredContent, got %s", rec.Body.String())
	}
}
