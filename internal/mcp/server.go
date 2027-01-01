package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"tether/internal/domain"
	"tether/internal/tide"
)

const (
	Protocol20250618 = "2025-06-18"
	Protocol20251125 = "2025-11-25"

	ServerTitle                = "Tether Mac Host, Herdr, Aquarium, Sorage, and Room Bridge"
	MaxServerInstructionsChars = 400
	ServerInstructions         = `Tether bridges Gemini to this macOS host: local Git repos/files/zsh/commits/tests (workspace_list, fs_read, fs_edit, term_exec); Herdr (herdr-core/hc, Herdr Desktop, agy, claude, codex, zcode); Aquarium skills/CLIs (aquarium_load, task-commit, gaori, mulgae, tide, seachart, sanho, podway, airlock, gul); Sorage (workspace="architect", sorage); Rendezvous rooms (room_turn, room_wait).`
)

// ToolError represents a structured domain error returned inside an MCP CallToolResult (`isError: true`).
type ToolError struct {
	Code    string
	Message string
	Details map[string]any
}

func (e *ToolError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// ToolHandler executes one named MCP tool call and returns a JSON-serializable structured payload or *ToolError / *domain.Error.
type ToolHandler func(ctx context.Context, args json.RawMessage) (any, error)

// AuditFunc records redacted MCP tool dispatch events without logging tokens or full file contents.
type AuditFunc func(category, event, outcome string, details map[string]any) error

// BearerVerifier validates an incoming HTTP `Authorization` header.
type BearerVerifier func(authHeader string) bool

// Server implements Streamable HTTP MCP (`POST /mcp`, revisions 2025-06-18 and 2025-11-25) behind OAuth 2.1 Bearer auth.
type Server struct {
	version      string
	profile      HostProfile
	serverTitle  string
	instructions string
	verify       BearerVerifier
	audit        AuditFunc
	catalog      []ToolDefinition
	byName       map[string]ToolDefinition
	handlers     map[string]ToolHandler
}

// NewServer creates a Streamable HTTP MCP server publishing Tether's default darwin 12-tool Aquarium catalog.
func NewServer(version string, verify BearerVerifier, audit AuditFunc) *Server {
	return NewServerWithProfile(version, defaultHostProfile(), verify, audit)
}

// NewServerWithProfile creates a Streamable HTTP MCP server tailored to the resolved HostProfile (12 tools for Aquarium, 11 tools for Standalone).
func NewServerWithProfile(version string, profile HostProfile, verify BearerVerifier, audit AuditFunc) *Server {
	norm := normalizeHostProfile(profile)
	cat := CatalogForProfile(norm)
	byName := make(map[string]ToolDefinition, len(cat))
	for _, t := range cat {
		byName[t.Name] = t
	}
	return &Server{
		version:      version,
		profile:      norm,
		serverTitle:  ServerTitleForProfile(norm),
		instructions: ServerInstructionsForProfile(norm),
		verify:       verify,
		audit:        audit,
		catalog:      cat,
		byName:       byName,
		handlers:     make(map[string]ToolHandler, len(cat)),
	}
}

// HasTool reports whether the named tool is part of this server's active catalog.
func (s *Server) HasTool(name string) bool {
	_, ok := s.byName[name]
	return ok
}

// Profile returns the normalized HostProfile active on this server.
func (s *Server) Profile() HostProfile {
	return s.profile
}

// RegisterTool wires an implementation handler for one of the active catalog tools.
func (s *Server) RegisterTool(name string, h ToolHandler) {
	s.handlers[name] = h
}

// RegisterHTTP mounts `/mcp` onto the daemon loopback HTTP mux.
func (s *Server) RegisterHTTP(mux *http.ServeMux) {
	mux.Handle("/mcp", s)
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if s.verify == nil || !s.verify(r.Header.Get("Authorization")) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="tether"`)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = tide.WriteJSON(w, map[string]any{
			"error":             "invalid_token",
			"error_description": "OAuth 2.1 Bearer access token required for /mcp",
		})
		return
	}

	switch r.Method {
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		w.Header().Set("Allow", "POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	case http.MethodPost:
	default:
		w.Header().Set("Allow", "POST, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	if protoHdr := strings.TrimSpace(r.Header.Get("MCP-Protocol-Version")); protoHdr != "" {
		if protoHdr != Protocol20250618 && protoHdr != Protocol20251125 && protoHdr != "2025-03-26" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = tide.WriteJSON(w, map[string]any{
				"error": fmt.Sprintf("unsupported MCP-Protocol-Version %q (supported: %s, %s)", protoHdr, Protocol20250618, Protocol20251125),
			})
			return
		}
	}

	if accept := strings.TrimSpace(r.Header.Get("Accept")); accept != "" {
		if !strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/event-stream") && !strings.Contains(accept, "*/*") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotAcceptable)
			_ = tide.WriteJSON(w, map[string]any{
				"error": "Accept must include application/json or text/event-stream",
			})
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4*1024*1024)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		writeRPCError(w, json.RawMessage("null"), -32700, "Parse error: unreadable request body")
		return
	}
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		writeRPCError(w, json.RawMessage("null"), -32600, "Invalid Request: expected single JSON-RPC 2.0 object")
		return
	}

	// Ensure strict key parsing for top-level JSON-RPC framing.
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &rawMap); err != nil {
		writeRPCError(w, json.RawMessage("null"), -32700, "Parse error: invalid JSON")
		return
	}

	var req rpcRequest
	if err := json.Unmarshal(trimmed, &req); err != nil {
		writeRPCError(w, json.RawMessage("null"), -32700, "Parse error: invalid JSON-RPC structure")
		return
	}

	_, hasID := rawMap["id"]
	idForError := json.RawMessage("null")
	if hasID && len(bytes.TrimSpace(req.ID)) > 0 {
		idForError = req.ID
	}

	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		writeRPCError(w, idForError, -32600, "Invalid Request: jsonrpc must be \"2.0\" and method must be non-empty")
		return
	}
	if hasID && !isValidRPCID(req.ID) {
		writeRPCError(w, json.RawMessage("null"), -32600, "Invalid Request: id must be a string, number, or null")
		return
	}

	// JSON-RPC notifications (no `id` member) return 202 Accepted with empty body per Streamable HTTP spec.
	if !hasID {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	switch req.Method {
	case "initialize":
		s.handleInitialize(w, req)
	case "ping":
		writeRPCResult(w, req.ID, map[string]any{})
	case "tools/list":
		writeRPCResult(w, req.ID, map[string]any{
			"tools": s.catalog,
		})
	case "tools/call":
		s.handleToolsCall(r.Context(), w, req)
	default:
		writeRPCError(w, req.ID, -32601, fmt.Sprintf("Method not found: %s", req.Method))
	}
}

func isValidRPCID(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return false
	}
	if bytes.Equal(t, []byte("null")) {
		return true
	}
	if t[0] == '"' {
		var s string
		return json.Unmarshal(t, &s) == nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.UseNumber()
	if err := dec.Decode(&num); err != nil {
		return false
	}
	return !dec.More() && (t[0] == '-' || (t[0] >= '0' && t[0] <= '9'))
}

func (s *Server) handleInitialize(w http.ResponseWriter, req rpcRequest) {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeRPCError(w, req.ID, -32602, "Invalid params for initialize")
			return
		}
	}

	negotiated := Protocol20251125
	if params.ProtocolVersion == Protocol20250618 {
		negotiated = Protocol20250618
	}

	var sid [12]byte
	_, _ = rand.Read(sid[:])
	w.Header().Set("Mcp-Session-Id", "mcp-"+hex.EncodeToString(sid[:]))

	writeRPCResult(w, req.ID, map[string]any{
		"protocolVersion": negotiated,
		"capabilities": map[string]any{
			"tools": map[string]any{
				"listChanged": false,
			},
		},
		"serverInfo": map[string]any{
			"name":    "tether",
			"title":   s.serverTitle,
			"version": s.version,
		},
		"instructions": s.instructions,
	})
}

func (s *Server) handleToolsCall(ctx context.Context, w http.ResponseWriter, req rpcRequest) {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if len(req.Params) == 0 || json.Unmarshal(req.Params, &params) != nil || strings.TrimSpace(params.Name) == "" {
		writeRPCError(w, req.ID, -32602, "Invalid params: tools/call requires tool `name`")
		return
	}

	if _, exists := s.byName[params.Name]; !exists {
		writeRPCError(w, req.ID, -32602, fmt.Sprintf("Invalid params: unknown tool %q", params.Name))
		return
	}

	args := bytes.TrimSpace(params.Arguments)
	if len(args) == 0 || bytes.Equal(args, []byte("null")) {
		args = []byte("{}")
	} else if args[0] != '{' {
		writeRPCError(w, req.ID, -32602, "Invalid params: tool `arguments` must be a JSON object")
		return
	}

	handler, wired := s.handlers[params.Name]
	if !wired || handler == nil {
		s.recordAudit(params.Name, "not_implemented")
		writeToolOutcome(w, req.ID, map[string]any{
			"ok": false,
			"error": map[string]any{
				"code":    "TOOL_NOT_AVAILABLE",
				"message": fmt.Sprintf("tool %q is not wired in this daemon instance", params.Name),
			},
		}, true)
		return
	}

	payload, err := handler(ctx, args)
	if err != nil {
		s.recordAudit(params.Name, "error")
		if derr, ok := domain.AsError(err); ok {
			errObj := map[string]any{
				"code":    derr.Code,
				"message": derr.Message,
			}
			for k, v := range derr.Details {
				errObj[k] = v
			}
			writeToolOutcome(w, req.ID, map[string]any{
				"ok":    false,
				"error": errObj,
			}, true)
			return
		}
		var toolErr *ToolError
		if errors.As(err, &toolErr) {
			errObj := map[string]any{
				"code":    toolErr.Code,
				"message": toolErr.Message,
			}
			for k, v := range toolErr.Details {
				errObj[k] = v
			}
			writeToolOutcome(w, req.ID, map[string]any{
				"ok":    false,
				"error": errObj,
			}, true)
			return
		}
		writeToolOutcome(w, req.ID, map[string]any{
			"ok": false,
			"error": map[string]any{
				"code":    "EXECUTION_FAILED",
				"message": err.Error(),
			},
		}, true)
		return
	}

	s.recordAudit(params.Name, "ok")
	writeToolOutcome(w, req.ID, payload, false)
}

func (s *Server) recordAudit(toolName, outcome string) {
	if s.audit != nil {
		_ = s.audit("mcp", "tools_call", outcome, map[string]any{"tool": toolName})
	}
}

func writeToolOutcome(w http.ResponseWriter, id json.RawMessage, structured any, isErr bool) {
	var textBuf bytes.Buffer
	_ = tide.WriteJSON(&textBuf, structured)
	text := strings.TrimRight(textBuf.String(), "\n")

	result := map[string]any{
		"content": []map[string]any{
			{
				"type": "text",
				"text": text,
			},
		},
		"structuredContent": structured,
		"isError":           isErr,
	}
	writeRPCResult(w, id, result)
}

func writeRPCResult(w http.ResponseWriter, id json.RawMessage, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = tide.WriteJSON(w, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	})
}

func writeRPCError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	_ = tide.WriteJSON(w, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": rpcError{
			Code:    code,
			Message: msg,
		},
	})
}
