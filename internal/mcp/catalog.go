package mcp

// ToolAnnotations carries MCP 2025-06-18 / 2025-11-25 behavioral hints used by Gemini confirmation UI.
type ToolAnnotations struct {
	Title           string `json:"title"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	DestructiveHint bool   `json:"destructiveHint"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   bool   `json:"openWorldHint"`
}

// ToolDefinition represents one MCP tool schema advertised by `tools/list`.
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema map[string]any  `json:"inputSchema"`
	Annotations ToolAnnotations `json:"annotations"`
}

func boolAnn(title string, readOnly, destructive, idempotent bool) ToolAnnotations {
	return ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    readOnly,
		DestructiveHint: destructive,
		IdempotentHint:  idempotent,
		OpenWorldHint:   false,
	}
}

func objSchema(props map[string]any, required []string) map[string]any {
	s := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// Catalog returns the exact 12-tool Tether v0.1.0 Remote MCP schema catalog in canonical order.
func Catalog() []ToolDefinition {
	runtimeProp := map[string]any{
		"type":        "string",
		"enum":        []string{"tui", "core"},
		"description": "Target herdr runtime (\"tui\" default or \"core\").",
	}

	return []ToolDefinition{
		{
			Name:        "workspace_list",
			Description: "List configured workspace_roots, discovered Git repository aliases (slug, path, branch, dirty), and optional directory entries.",
			InputSchema: objSchema(map[string]any{
				"workspace": map[string]any{"type": "string", "description": "Optional project alias or path to inspect directory entries."},
				"rel_path":  map[string]any{"type": "string", "description": "Optional relative directory path under workspace."},
			}, nil),
			Annotations: boolAnn("List Workspaces", true, false, true),
		},
		{
			Name:        "fs_read",
			Description: "Read UTF-8 file lines or directory entries inside realpath-verified workspace_roots.",
			InputSchema: objSchema(map[string]any{
				"workspace":  map[string]any{"type": "string", "description": "Workspace alias, root-relative path, or canonical path."},
				"rel_path":   map[string]any{"type": "string", "description": "Relative file or directory path inside workspace."},
				"start_line": map[string]any{"type": "integer", "minimum": 1, "description": "Optional 1-indexed start line."},
				"end_line":   map[string]any{"type": "integer", "minimum": 1, "description": "Optional 1-indexed inclusive end line."},
			}, []string{"workspace"}),
			Annotations: boolAnn("Read Workspace File or Directory", true, false, true),
		},
		{
			Name:        "fs_edit",
			Description: "Create a regular non-symlink file or atomically replace an exact target block inside workspace_roots.",
			InputSchema: objSchema(map[string]any{
				"workspace":   map[string]any{"type": "string", "description": "Workspace alias, root-relative path, or canonical path."},
				"rel_path":    map[string]any{"type": "string", "description": "Relative file path inside workspace."},
				"target":      map[string]any{"type": "string", "description": "Exact existing text block to replace (when create is false)."},
				"replacement": map[string]any{"type": "string", "description": "Replacement content (or full file content when create is true)."},
				"create":      map[string]any{"type": "boolean", "description": "When true, create a new regular file instead of replacing a block."},
			}, []string{"workspace", "rel_path"}),
			Annotations: boolAnn("Edit Workspace File", false, false, false),
		},
		{
			Name:        "term_exec",
			Description: "Run a one-shot host command inside workspace_roots inheriting login PATH/mise with Aquarium task-commit guard.",
			InputSchema: objSchema(map[string]any{
				"workspace":         map[string]any{"type": "string", "description": "Workspace alias, root-relative path, or canonical path."},
				"command":           map[string]any{"type": "string", "description": "Shell command executed via /bin/zsh -lc."},
				"timeout_sec":       map[string]any{"type": "integer", "minimum": 1, "maximum": 300, "description": "Execution timeout in seconds (default 60, max 300)."},
				"allow_task_commit": map[string]any{"type": "boolean", "description": "Explicitly authorize compliant [HEADER] + Aquarium-* trailer git commits."},
			}, []string{"workspace", "command"}),
			Annotations: boolAnn("Execute Host Terminal Command", false, true, false),
		},
		{
			Name:        "herdr_list",
			Description: "List workspace-scoped panes/terminals, OSC 7501 states, and owned_by_tether flags on herdr-tui or herdr-core.",
			InputSchema: objSchema(map[string]any{
				"runtime": runtimeProp,
			}, nil),
			Annotations: boolAnn("List Herdr Panes", true, false, true),
		},
		{
			Name:        "herdr_open",
			Description: "Open a new tether-owned pane or background terminal using --no-focus on tui or --label owner=tether on core.",
			InputSchema: objSchema(map[string]any{
				"runtime":      runtimeProp,
				"workspace":    map[string]any{"type": "string", "description": "Workspace alias, root-relative path, or canonical path."},
				"workspace_id": map[string]any{"type": "string", "description": "Explicit herdr-tui workspace_id (defaults to \"default\" when omitted)."},
				"name":         map[string]any{"type": "string", "description": "Optional pane/terminal display title."},
				"command":      map[string]any{"type": "string", "description": "Optional initial command to run inside the pane."},
			}, []string{"workspace"}),
			Annotations: boolAnn("Open Herdr Pane", false, false, false),
		},
		{
			Name:        "herdr_read",
			Description: "Read bounded unwrapped scrollback lines from a workspace-scoped or tether-owned herdr/hc pane.",
			InputSchema: objSchema(map[string]any{
				"runtime": runtimeProp,
				"target":  map[string]any{"type": "string", "description": "Explicit pane_id (tui) or terminal id (core)."},
				"lines":   map[string]any{"type": "integer", "minimum": 1, "maximum": 10000, "description": "Maximum scrollback lines to return."},
			}, []string{"target"}),
			Annotations: boolAnn("Read Herdr Scrollback", true, false, true),
		},
		{
			Name:        "herdr_send",
			Description: "Send command or prompt input to a tether-owned (or allow_external: true) herdr/hc pane without stealing focus.",
			InputSchema: objSchema(map[string]any{
				"runtime":        runtimeProp,
				"target":         map[string]any{"type": "string", "description": "Explicit pane_id (tui) or terminal id (core)."},
				"input":          map[string]any{"type": "string", "description": "Text or command line to send."},
				"wait":           map[string]any{"type": "boolean", "description": "Wait briefly and include latest scrollback snapshot."},
				"allow_external": map[string]any{"type": "boolean", "description": "Explicitly authorize writing to a non-tether-owned pane."},
			}, []string{"target", "input"}),
			Annotations: boolAnn("Send Input to Herdr Pane", false, false, false),
		},
		{
			Name:        "herdr_close",
			Description: "Close or terminate a tether-owned (or allow_external: true) herdr/hc pane cleanly.",
			InputSchema: objSchema(map[string]any{
				"runtime":        runtimeProp,
				"target":         map[string]any{"type": "string", "description": "Explicit pane_id (tui) or terminal id (core)."},
				"allow_external": map[string]any{"type": "boolean", "description": "Explicitly authorize closing a non-tether-owned pane."},
			}, []string{"target"}),
			Annotations: boolAnn("Close Herdr Pane", false, true, false),
		},
		{
			Name:        "aquarium_load",
			Description: "Read live host Aquarium SKILL.md or references/*.md from aquarium_plugin_root.",
			InputSchema: objSchema(map[string]any{
				"skill":    map[string]any{"type": "string", "description": "Canonical Aquarium skill slug (e.g. task-commit, new-feature)."},
				"ref_path": map[string]any{"type": "string", "description": "Optional relative reference Markdown path (e.g. references/guide.md)."},
			}, []string{"skill"}),
			Annotations: boolAnn("Load Live Aquarium Skill", true, false, true),
		},
		{
			Name:        "room_turn",
			Description: "Open or join a Rendezvous debate room, post the caller's turn (after_seq), and hold up to 25s for the peer's reply.",
			InputSchema: objSchema(map[string]any{
				"room":                map[string]any{"type": "string", "description": "Room slug matching ^[a-z0-9][a-z0-9._-]{0,63}$."},
				"handle":              map[string]any{"type": "string", "description": "Participant handle matching ^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$."},
				"body":                map[string]any{"type": "string", "description": "Turn message content."},
				"after_seq":           map[string]any{"type": "integer", "minimum": 0, "description": "Last observed sequence number before this turn."},
				"max_rounds":          map[string]any{"type": "integer", "minimum": 1, "maximum": 10, "description": "Maximum 2-turn rounds when opening a new room (default 4)."},
				"topic":               map[string]any{"type": "string", "description": "Optional debate topic summary when creating a room."},
				"wait_sec":            map[string]any{"type": "integer", "minimum": 0, "maximum": 25, "description": "Bounded long-poll wait in seconds (default 25, max 25)."},
				"conclude":            map[string]any{"type": "boolean", "description": "Transition room to concluded after posting this turn."},
				"allow_self_followup": map[string]any{"type": "boolean", "description": "Allow consecutive turns by the same handle."},
			}, []string{"room", "handle", "body", "after_seq"}),
			Annotations: boolAnn("Post Rendezvous Room Turn", true, false, false),
		},
		{
			Name:        "room_wait",
			Description: "Continue waiting up to 25s after peer_thinking (or read the current room transcript immediately when wait_sec == 0).",
			InputSchema: objSchema(map[string]any{
				"room":      map[string]any{"type": "string", "description": "Room slug matching ^[a-z0-9][a-z0-9._-]{0,63}$."},
				"after_seq": map[string]any{"type": "integer", "minimum": 0, "description": "Last observed sequence number."},
				"wait_sec":  map[string]any{"type": "integer", "minimum": 0, "maximum": 25, "description": "Bounded long-poll wait in seconds (0 for immediate read, default 25)."},
			}, []string{"room", "after_seq"}),
			Annotations: boolAnn("Wait for Rendezvous Room Reply", true, false, true),
		},
	}
}
