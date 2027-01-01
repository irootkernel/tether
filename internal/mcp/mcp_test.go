package mcp_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

var _ = Describe("Two-track HostProfile resolution and 4-profile MCP metadata", func() {
	bannedStandaloneTokens := []string{
		"aquarium",
		"sorage",
		"gaori",
		"mulgae",
		"tide",
		"seachart",
		"sanho",
		"podway",
		"airlock",
		"dolgorae",
		"haepari",
		"haeryong",
		"gul",
		"architect",
		"task-commit",
		"aquarium_load",
	}

	It("enforces Safeguard 1 (unmounted volume protection) and deterministic TETHER_IGNORE_LOCAL_CONFIG resolution", func() {
		// Safeguard 1: explicit aquarium_plugin_root unconditionally selects Aquarium without stat or home lookup.
		unmountedPath := "/Vol" + "umes/Unmounted/aquarium"
		homeCalls := 0
		pUnmounted := mcp.ResolveHostProfile("darwin", unmountedPath, func(k string) string {
			if k == "TETHER_IGNORE_LOCAL_CONFIG" {
				return "1"
			}
			return ""
		}, func() (string, error) {
			homeCalls++
			return "", errors.New("userHomeDir must not be called when aquarium_plugin_root is set")
		})
		Expect(pUnmounted).To(Equal(mcp.HostProfile{
			GOOS:       "darwin",
			ShellLabel: "/bin/zsh -lc",
			Mode:       mcp.ProfileAquarium,
		}))
		Expect(homeCalls).To(Equal(0))

		// Default empty goos resolves to runtime.GOOS.
		pDefaultOS := mcp.ResolveHostProfile("", unmountedPath, nil, nil)
		Expect(pDefaultOS.GOOS).To(Equal(runtime.GOOS))
		Expect(pDefaultOS.Mode).To(Equal(mcp.ProfileAquarium))

		// Create a real temp home with .gemini/config/plugins/aquarium directory.
		fakeHome := GinkgoT().TempDir()
		aqDir := filepath.Join(fakeHome, ".gemini", "config", "plugins", "aquarium")
		Expect(os.MkdirAll(aqDir, 0o700)).To(Succeed())

		// TETHER_IGNORE_LOCAL_CONFIG=1 forces Standalone even when default plugin dir exists.
		pIgnored := mcp.ResolveHostProfile("windows", "", func(k string) string {
			if k == "TETHER_IGNORE_LOCAL_CONFIG" {
				return "1"
			}
			return ""
		}, func() (string, error) {
			return fakeHome, nil
		})
		Expect(pIgnored).To(Equal(mcp.HostProfile{
			GOOS:       "windows",
			ShellLabel: "PowerShell (pwsh)",
			Mode:       mcp.ProfileStandalone,
		}))

		// When TETHER_IGNORE_LOCAL_CONFIG is unset/empty, default plugin dir selects Aquarium.
		pDetected := mcp.ResolveHostProfile("darwin", "", func(string) string { return "" }, func() (string, error) {
			return fakeHome, nil
		})
		Expect(pDetected).To(Equal(mcp.HostProfile{
			GOOS:       "darwin",
			ShellLabel: "/bin/zsh -lc",
			Mode:       mcp.ProfileAquarium,
		}))

		// When default plugin dir is absent, resolves to Standalone.
		emptyHome := GinkgoT().TempDir()
		pAbsent := mcp.ResolveHostProfile("windows", "", func(string) string { return "" }, func() (string, error) {
			return emptyHome, nil
		})
		Expect(pAbsent).To(Equal(mcp.HostProfile{
			GOOS:       "windows",
			ShellLabel: "PowerShell (pwsh)",
			Mode:       mcp.ProfileStandalone,
		}))
	})

	It("publishes valid ASCII, period-free, <= 400-rune, <= 16 KiB catalogs across all 4 HostProfile combinations", func() {
		profiles := []mcp.HostProfile{
			{GOOS: "darwin", ShellLabel: "/bin/zsh -lc", Mode: mcp.ProfileAquarium},
			{GOOS: "windows", ShellLabel: "PowerShell (pwsh)", Mode: mcp.ProfileAquarium},
			{GOOS: "darwin", ShellLabel: "/bin/zsh -lc", Mode: mcp.ProfileStandalone},
			{GOOS: "windows", ShellLabel: "PowerShell (pwsh)", Mode: mcp.ProfileStandalone},
		}

		for _, prof := range profiles {
			srv := mcp.NewServerWithProfile("0.1.1", prof, func(h string) bool { return h == "Bearer ok" }, nil)
			Expect(srv.Profile()).To(Equal(prof))

			ws := workspace.NewManager(func() (config.Config, error) { return config.Default(), nil }, nil, nil)
			mcp.RegisterDomainTools(srv, ws, nil, nil)

			// Verify initialize payload.
			initReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`))
			initReq.Header.Set("Authorization", "Bearer ok")
			initRec := httptest.NewRecorder()
			srv.ServeHTTP(initRec, initReq)
			Expect(initRec.Code).To(Equal(http.StatusOK))

			var initResp struct {
				Result struct {
					ServerInfo struct {
						Title string `json:"title"`
					} `json:"serverInfo"`
					Instructions string `json:"instructions"`
				} `json:"result"`
			}
			Expect(json.Unmarshal(initRec.Body.Bytes(), &initResp)).To(Succeed())

			title := initResp.Result.ServerInfo.Title
			instr := initResp.Result.Instructions
			Expect(title).To(Equal(mcp.ServerTitleForProfile(prof)))
			Expect(instr).To(Equal(mcp.ServerInstructionsForProfile(prof)))
			Expect(utf8.RuneCountInString(instr)).To(BeNumerically(">", 0))
			Expect(utf8.RuneCountInString(instr)).To(BeNumerically("<=", mcp.MaxServerInstructionsChars))
			Expect(strings.TrimSuffix(instr, ".")).NotTo(ContainSubstring("."))
			for _, r := range title + instr {
				Expect(r).To(BeNumerically("<=", 127), "profile %+v metadata must be ASCII-only", prof)
			}

			// Verify tools/list payload.
			listReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
			listReq.Header.Set("Authorization", "Bearer ok")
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
			tools := listResp.Result.Tools

			for _, tool := range tools {
				Expect(tool.Title).NotTo(BeEmpty())
				Expect(tool.Title).To(Equal(tool.Annotations.Title))
				Expect(strings.TrimSuffix(tool.Description, ".")).NotTo(ContainSubstring("."), "profile %+v tool %s has mid-sentence period", prof, tool.Name)
				for _, r := range tool.Description {
					Expect(r).To(BeNumerically("<=", 127))
				}
			}

			byName := make(map[string]mcp.ToolDefinition, len(tools))
			for _, t := range tools {
				byName[t.Name] = t
			}

			if prof.GOOS == "windows" {
				Expect(title).To(ContainSubstring("Windows"))
				Expect(instr).To(ContainSubstring("Windows"))
				Expect(instr).To(ContainSubstring("PowerShell (pwsh)"))
				Expect(byName["workspace_list"].Description).To(ContainSubstring("Windows"))
				Expect(byName["fs_read"].Description).To(ContainSubstring("Windows"))
				Expect(byName["fs_edit"].Description).To(ContainSubstring("Windows"))
				Expect(byName["term_exec"].Description).To(ContainSubstring("PowerShell (pwsh)"))
				props, _ := byName["term_exec"].InputSchema["properties"].(map[string]any)
				cmdProp, _ := props["command"].(map[string]any)
				Expect(cmdProp["description"]).To(ContainSubstring("pwsh.exe"))
				Expect(cmdProp["description"]).To(ContainSubstring("powershell.exe"))
				Expect(byName["room_turn"].Description).To(ContainSubstring("Windows"))
				Expect(byName["room_wait"].Description).To(ContainSubstring("Windows"))
			} else {
				Expect(title).To(ContainSubstring("Mac"))
				Expect(instr).To(ContainSubstring("macOS"))
			}

			if prof.Mode == mcp.ProfileAquarium {
				Expect(tools).To(HaveLen(12))
				Expect(srv.HasTool("aquarium_load")).To(BeTrue())
				if prof.GOOS == "darwin" {
					Expect(title).To(Equal(mcp.ServerTitle))
					Expect(instr).To(Equal(mcp.ServerInstructions))
					Expect(mcp.CatalogForProfile(prof)).To(Equal(mcp.Catalog()))
					gotJSON, err := json.Marshal(tools)
					Expect(err).NotTo(HaveOccurred())
					wantJSON, err := json.Marshal(mcp.Catalog())
					Expect(err).NotTo(HaveOccurred())
					Expect(gotJSON).To(Equal(wantJSON))
					const pinnedDarwinAquariumCatalogV011SHA256 = "91a8b03fcebadd3346b2930db605a17c4c3aaabca8833f0b424f04c588b72032"
					sum := sha256.Sum256(gotJSON)
					Expect(hex.EncodeToString(sum[:])).To(Equal(pinnedDarwinAquariumCatalogV011SHA256))
				}
			} else {
				Expect(tools).To(HaveLen(11))
				Expect(srv.HasTool("aquarium_load")).To(BeFalse())
				Expect(byName).NotTo(HaveKey("aquarium_load"))

				// Verify zero banned tokens anywhere in title, instructions, or serialized tools/list JSON.
				combinedLower := strings.ToLower(title + "\n" + instr + "\n" + listRec.Body.String())
				for _, tok := range bannedStandaloneTokens {
					Expect(combinedLower).NotTo(ContainSubstring(tok), "Standalone profile %+v leaked banned token %q", prof, tok)
				}

				// Verify Pure Herdr delegation tokens appear in Standalone instructions.
				Expect(instr).To(ContainSubstring("Pure Herdr"))
				Expect(instr).To(ContainSubstring("herdr_open"))
				Expect(instr).To(ContainSubstring("herdr_send"))
				Expect(instr).To(ContainSubstring("herdr_read"))
				Expect(instr).To(ContainSubstring("OSC 7501"))
				Expect(instr).To(ContainSubstring("herdr_close"))
				Expect(instr).To(ContainSubstring("room_turn"))
				Expect(instr).To(ContainSubstring("room_wait"))

				// Verify tools/call aquarium_load is rejected with JSON-RPC -32602.
				aqReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"aquarium_load","arguments":{"skill":"task-commit"}}}`))
				aqReq.Header.Set("Authorization", "Bearer ok")
				aqRec := httptest.NewRecorder()
				srv.ServeHTTP(aqRec, aqReq)
				Expect(aqRec.Code).To(Equal(http.StatusOK))
				Expect(aqRec.Body.String()).To(ContainSubstring("-32602"))
				Expect(aqRec.Body.String()).To(ContainSubstring("unknown tool"))
			}
		}
	})
})
