package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/herdr"
	"tether/internal/mcp"
	"tether/internal/workspace"
)

func TestMCP(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal MCP Suite")
}

var _ = Describe("Streamable HTTP MCP server, bearer auth, and 12-tool catalog", func() {
	It("enforces Bearer auth, negotiates both protocol revisions, and publishes the exact 12-tool catalog", func() {
		srv := mcp.NewServer("0.1.0", func(h string) bool {
			return h == "Bearer valid-secret-token"
		}, nil)

		srv.RegisterTool("workspace_list", func(_ context.Context, _ json.RawMessage) (any, error) {
			return map[string]any{"roots": []string{"/tmp/demo"}}, nil
		})

		unauthRec := httptest.NewRecorder()
		srv.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`)))
		Expect(unauthRec.Code).To(Equal(http.StatusUnauthorized))
		Expect(unauthRec.Header().Get("WWW-Authenticate")).To(HavePrefix("Bearer"))

		for _, rev := range []string{mcp.Protocol20250618, mcp.Protocol20251125, "2025-03-26"} {
			body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"` + rev + `","capabilities":{},"clientInfo":{"name":"gemini","version":"1.0"}}}`
			req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer valid-secret-token")
			req.Header.Set("Accept", "application/json, text/event-stream")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(http.StatusOK))
			var resp struct {
				Result struct {
					ProtocolVersion string `json:"protocolVersion"`
					ServerInfo      struct {
						Name    string `json:"name"`
						Title   string `json:"title"`
						Version string `json:"version"`
					} `json:"serverInfo"`
					Instructions string `json:"instructions"`
				} `json:"result"`
			}
			Expect(json.Unmarshal(rec.Body.Bytes(), &resp)).To(Succeed())
			wantProto := rev
			if rev == "2025-03-26" {
				wantProto = mcp.Protocol20251125
			}
			Expect(resp.Result.ProtocolVersion).To(Equal(wantProto))
			Expect(resp.Result.ServerInfo.Title).To(Equal(mcp.ServerTitle))
			Expect(utf8.RuneCountInString(resp.Result.Instructions)).To(BeNumerically("<=", mcp.MaxServerInstructionsChars))
			Expect(strings.TrimSuffix(resp.Result.Instructions, ".")).NotTo(ContainSubstring("."))
			for _, r := range resp.Result.Instructions {
				Expect(r).To(BeNumerically("<=", 127), "public ServerInstructions must remain ASCII/English-only")
			}
			for _, kw := range []string{
				"Tether", "macOS", "commits", "tests", "Herdr", "Aquarium",
				"Sorage", "architect", "Rendezvous", "gaori", "mulgae", "tide", "seachart",
				"sanho", "podway", "airlock", "gul",
			} {
				Expect(resp.Result.Instructions).To(ContainSubstring(kw))
			}
		}

		notifReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
		notifReq.Header.Set("Authorization", "Bearer valid-secret-token")
		notifRec := httptest.NewRecorder()
		srv.ServeHTTP(notifRec, notifReq)
		Expect(notifRec.Code).To(Equal(http.StatusAccepted))
		Expect(notifRec.Body.Len()).To(Equal(0))

		listReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":"list-1","method":"tools/list"}`))
		listReq.Header.Set("Authorization", "Bearer valid-secret-token")
		listRec := httptest.NewRecorder()
		srv.ServeHTTP(listRec, listReq)
		Expect(listRec.Code).To(Equal(http.StatusOK))
		Expect(listRec.Body.Len()).To(BeNumerically("<=", mcp.MaxToolsListBytes))

		var listResp struct {
			Result struct {
				Tools []mcp.ToolDefinition `json:"tools"`
			} `json:"result"`
		}
		Expect(json.Unmarshal(listRec.Body.Bytes(), &listResp)).To(Succeed())

		type wantHint struct {
			name        string
			readOnly    bool
			destructive bool
			idempotent  bool
			openWorld   bool
			keywords    []string
		}
		expected := []wantHint{
			{"workspace_list", true, false, true, false, []string{"Tether:", "sync", "macOS", "Git", "architect", "Sorage"}},
			{"fs_read", true, false, true, false, []string{"Tether:", "Mac", "macOS", "roadmap", "dossier", "directory", "workspace_roots"}},
			{"fs_edit", false, false, false, false, []string{"Tether:", "update", "Mac", "macOS", "roadmap", "dossier", "atomically", "workspace_roots"}},
			{"term_exec", false, true, false, false, []string{"Tether:", "/bin/zsh -lc", "commit", "push", "Sorage", "handoff", "sorage", "gaori", "mulgae", "tide", "seachart", "sanho", "podway", "airlock", "dolgorae", "haepari", "haeryong", "gul", "task-commit"}},
			{"herdr_list", true, false, true, false, []string{"Tether:", "reviewer/worker", "Herdr", "herdr-core", "hc", "Herdr Desktop"}},
			{"herdr_open", false, false, false, false, []string{"Tether:", "reviewer/worker", "Herdr", "herdr-core", "hc", "agy", "claude", "codex", "zcode", "owner=tether"}},
			{"herdr_read", true, false, true, false, []string{"Tether:", "review", "Herdr", "herdr-core", "hc", "scrollback"}},
			{"herdr_send", false, false, false, false, []string{"Tether:", "review/re-review", "Herdr", "herdr-core", "hc", "agy", "claude", "codex", "zcode"}},
			{"herdr_close", false, true, false, false, []string{"Tether:", "reviewer/worker/subagent", "Herdr", "herdr-core", "hc", "allow_external"}},
			{"aquarium_load", true, false, true, false, []string{"Tether:", "Aquarium", "SKILL markdown", "new-feature", "herdr-review", "herdr-review-repeat", "task-commit", "epic-handler", "release-handler", "tool-adoption", "war-room"}},
			{"room_turn", true, false, false, false, []string{"Tether:", "Rendezvous", "debate", "Gemini", "25s"}},
			{"room_wait", true, false, true, false, []string{"Tether:", "Rendezvous", "Mac coding", "peer_thinking", "25s"}},
		}

		Expect(listResp.Result.Tools).To(HaveLen(len(expected)))
		var gotHints []wantHint
		for i, tool := range listResp.Result.Tools {
			Expect(tool.Title).NotTo(BeEmpty())
			Expect(tool.Title).To(Equal(tool.Annotations.Title))
			for _, r := range tool.Description {
				Expect(r).To(BeNumerically("<=", 127), "tool %s description must remain ASCII/English-only", tool.Name)
			}
			Expect(strings.TrimSuffix(tool.Description, ".")).NotTo(ContainSubstring("."), "tool %s description must not contain mid-sentence periods that truncate deferred-tool indexing", tool.Name)
			for _, kw := range expected[i].keywords {
				Expect(tool.Description).To(ContainSubstring(kw), "tool %s missing keyword %q", tool.Name, kw)
			}
			gotHints = append(gotHints, wantHint{
				name:        tool.Name,
				readOnly:    tool.Annotations.ReadOnlyHint,
				destructive: tool.Annotations.DestructiveHint,
				idempotent:  tool.Annotations.IdempotentHint,
				openWorld:   tool.Annotations.OpenWorldHint,
				keywords:    expected[i].keywords,
			})
		}
		Expect(gotHints).To(Equal(expected))

		for _, tool := range listResp.Result.Tools {
			if strings.HasPrefix(tool.Name, "herdr_") {
				props, _ := tool.InputSchema["properties"].(map[string]any)
				Expect(props).To(HaveKey("session"))
				rtProp, _ := props["runtime"].(map[string]any)
				enumSlice, _ := rtProp["enum"].([]any)
				Expect(enumSlice).To(Equal([]any{"core"}))
				if tool.Name == "herdr_open" {
					Expect(props).NotTo(HaveKey("workspace_id"))
				}
			}
		}

		callReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"workspace_list","arguments":{}}}`))
		callReq.Header.Set("Authorization", "Bearer valid-secret-token")
		callRec := httptest.NewRecorder()
		srv.ServeHTTP(callRec, callReq)
		Expect(callRec.Code).To(Equal(http.StatusOK))
		Expect(callRec.Body.String()).To(ContainSubstring(`"/tmp/demo"`))

		badToolReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"nonexistent_tool"}}`))
		badToolReq.Header.Set("Authorization", "Bearer valid-secret-token")
		badToolRec := httptest.NewRecorder()
		srv.ServeHTTP(badToolRec, badToolReq)
		Expect(badToolRec.Body.String()).To(ContainSubstring("-32602"))
	})

	It("serializes structured domain errors into MCP tool error payloads", func() {
		srv := mcp.NewServer("0.1.0", func(h string) bool { return h == "Bearer ok" }, nil)
		ws := workspace.NewManager(func() (config.Config, error) { return config.Default(), nil }, nil, nil)
		mcp.RegisterDomainTools(srv, ws, nil, nil)

		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"workspace_list","arguments":{}}}`))
		req.Header.Set("Authorization", "Bearer ok")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Body.String()).To(ContainSubstring(`"isError":true`))
		Expect(rec.Body.String()).To(ContainSubstring(`"WORKSPACE_NOT_CONFIGURED"`))
	})

	It("fails closed with UNSUPPORTED_RUNTIME on null or whitespace runtime args via MCP without invoking hc", func() {
		srv := mcp.NewServer("0.1.0", func(h string) bool { return h == "Bearer ok" }, nil)
		ws := workspace.NewManager(func() (config.Config, error) { return config.Default(), nil }, nil, nil)
		hcCalls := 0
		hd := herdr.NewManager(ws, func(string) string { return "/custom/hc" }, func(_ context.Context, _ string, _ []string, _ []string) ([]byte, []byte, error) {
			hcCalls++
			return nil, nil, errors.New("unexpected hc invocation")
		})
		mcp.RegisterDomainTools(srv, ws, hd, nil)

		cases := []string{
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"herdr_list","arguments":{"runtime":null}}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"herdr_list","arguments":{"Runtime":null}}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"herdr_open","arguments":{"runtime":" ","workspace":"tether"}}}`,
			`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"herdr_read","arguments":{"runtime":" core ","target":"t3"}}}`,
			`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"herdr_send","arguments":{"runtime":null,"target":"t3","input":"ls"}}}`,
			`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"herdr_close","arguments":{"runtime":null,"target":"t3"}}}`,
		}
		for _, body := range cases {
			req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer ok")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(http.StatusOK))
			Expect(rec.Body.String()).To(ContainSubstring(`"isError":true`))
			Expect(rec.Body.String()).To(ContainSubstring(`"UNSUPPORTED_RUNTIME"`))
		}
		Expect(hcCalls).To(Equal(0))
	})
})
