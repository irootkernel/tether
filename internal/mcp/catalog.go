package mcp

// MaxToolsListBytes bounds Tether's serialized `tools/list` JSON response to prevent internal schema bloat.
const MaxToolsListBytes = 16 * 1024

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
	Title       string          `json:"title,omitempty"`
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

// Catalog returns the exact 12-tool Tether Remote MCP schema catalog in canonical order.
func Catalog() []ToolDefinition {
	listRuntimeProp := map[string]any{
		"type":        "string",
		"enum":        []string{"all", "tui", "core"},
		"description": "Target herdr runtime (\"all\" default aggregates live herdr-tui sessions and Herdr Desktop herdr-core; or \"tui\" / \"core\").",
	}
	runtimeProp := map[string]any{
		"type":        "string",
		"enum":        []string{"tui", "core"},
		"description": "Target herdr runtime (\"tui\" for herdr-tui or \"core\" for Herdr Desktop / herdr-core).",
	}
	sessionProp := map[string]any{
		"type":        "string",
		"description": "Optional session selector matching ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$ (e.g. \"work\", \"backend\" on tui, or \"default\" on core). Required when multiple candidate sessions are active.",
	}

	return []ToolDefinition{
		{
			Name:        "workspace_list",
			Title:       "List Workspaces",
			Description: "Discover local macOS/Mac Git repositories, workspace_roots aliases (including architect for Sorage), branch/dirty status, and directory entries.",
			InputSchema: objSchema(map[string]any{
				"workspace": map[string]any{"type": "string", "description": "Optional project alias or path to inspect directory entries."},
				"rel_path":  map[string]any{"type": "string", "description": "Optional relative directory path under workspace."},
			}, nil),
			Annotations: boolAnn("List Workspaces", true, false, true),
		},
		{
			Name:        "fs_read",
			Title:       "Read Workspace File or Directory",
			Description: "Read local Mac/macOS workspace UTF-8 file lines or list directory entries inside realpath-verified workspace_roots (no separate fs_list).",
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
			Title:       "Edit Workspace File",
			Description: "Edit local Mac/macOS workspace files: create a regular non-symlink file or atomically replace an exact target block inside workspace_roots.",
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
			Title:       "Execute Host Terminal Command",
			Description: "Run Mac/macOS shell (/bin/zsh -lc): Sorage handoff (sorage inbox/get/fetch/send/memo), git, make, gaori, mulgae, tide, seachart, task-commit guard.",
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
			Title:       "List Herdr Panes",
			Description: "List Herdr (herdr-tui and Herdr Desktop herdr-core/hc) sessions, coding-agent panes, terminals, OSC 7501 states, and owned_by_tether flags.",
			InputSchema: objSchema(map[string]any{
				"runtime": listRuntimeProp,
				"session": sessionProp,
			}, nil),
			Annotations: boolAnn("List Herdr Panes", true, false, true),
		},
		{
			Name:        "herdr_open",
			Title:       "Open Herdr Pane",
			Description: "Open a Herdr terminal (herdr-tui or Herdr Desktop herdr-core/hc) for agy, claude, codex, or zcode with --no-focus and owner=tether; fails closed on ambiguity.",
			InputSchema: objSchema(map[string]any{
				"runtime":      runtimeProp,
				"session":      sessionProp,
				"workspace":    map[string]any{"type": "string", "description": "Workspace alias, root-relative path, or canonical path."},
				"workspace_id": map[string]any{"type": "string", "description": "Optional explicit herdr-tui workspace_id matching ^w[0-9]+$ (when omitted, matches an existing project-cwd workspace via tab create --no-focus or creates a dedicated project workspace via workspace create --no-focus)."},
				"name":         map[string]any{"type": "string", "description": "Optional pane/tab label (tui) or terminal slug matching ^[a-z0-9_-]{1,32}$ (core)."},
				"command":      map[string]any{"type": "string", "description": "Optional initial command to run inside the newly created pane or terminal."},
			}, []string{"workspace"}),
			Annotations: boolAnn("Open Herdr Pane", false, false, false),
		},
		{
			Name:        "herdr_read",
			Title:       "Read Herdr Scrollback",
			Description: "Read Herdr (herdr-tui or Herdr Desktop/hc) scrollback lines from an existing workspace-scoped or tether-owned pane without opening a new pane.",
			InputSchema: objSchema(map[string]any{
				"runtime": runtimeProp,
				"session": sessionProp,
				"target":  map[string]any{"type": "string", "description": "Explicit pane_id (e.g. w1:p1 on tui) or terminal address/id (e.g. t3 on core)."},
				"lines":   map[string]any{"type": "integer", "minimum": 1, "maximum": 500, "description": "Maximum scrollback lines to return (1-500)."},
			}, []string{"target"}),
			Annotations: boolAnn("Read Herdr Scrollback", true, false, true),
		},
		{
			Name:        "herdr_send",
			Title:       "Send Input to Herdr Pane",
			Description: "Send prompts or commands to a Herdr (herdr-tui or Herdr Desktop herdr-core/hc) coding-agent pane (agy, claude, codex, zcode) without stealing focus.",
			InputSchema: objSchema(map[string]any{
				"runtime":        runtimeProp,
				"session":        sessionProp,
				"target":         map[string]any{"type": "string", "description": "Explicit pane_id (e.g. w1:p1 on tui) or terminal address/id (e.g. t3 on core)."},
				"input":          map[string]any{"type": "string", "description": "Command line or multiline prompt text to send."},
				"wait":           map[string]any{"type": "boolean", "description": "Wait for activity/turn completion and attach a latest scrollback snapshot."},
				"allow_external": map[string]any{"type": "boolean", "description": "Explicitly authorize writing to a non-tether-owned existing pane."},
			}, []string{"target", "input"}),
			Annotations: boolAnn("Send Input to Herdr Pane", false, false, false),
		},
		{
			Name:        "herdr_close",
			Title:       "Close Herdr Pane",
			Description: "Close or terminate a tether-owned (or allow_external: true) Herdr (herdr-tui or Herdr Desktop herdr-core/hc) pane or terminal cleanly.",
			InputSchema: objSchema(map[string]any{
				"runtime":        runtimeProp,
				"session":        sessionProp,
				"target":         map[string]any{"type": "string", "description": "Explicit pane_id (e.g. w1:p1 on tui) or terminal address/id (e.g. t3 on core)."},
				"allow_external": map[string]any{"type": "boolean", "description": "Explicitly authorize closing a non-tether-owned existing pane."},
			}, []string{"target"}),
			Annotations: boolAnn("Close Herdr Pane", false, true, false),
		},
		{
			Name:        "aquarium_load",
			Title:       "Load Live Aquarium Skill",
			Description: "Load live host Aquarium SKILL markdown or reference guides (new-feature, herdr-review, task-commit, epic-handler, war-room) from aquarium_plugin_root.",
			InputSchema: objSchema(map[string]any{
				"skill":    map[string]any{"type": "string", "description": "Canonical Aquarium skill slug (e.g. task-commit, new-feature)."},
				"ref_path": map[string]any{"type": "string", "description": "Optional relative reference Markdown path (e.g. references/guide.md)."},
			}, []string{"skill"}),
			Annotations: boolAnn("Load Live Aquarium Skill", true, false, true),
		},
		{
			Name:        "room_turn",
			Title:       "Post Rendezvous Room Turn",
			Description: "Post a turn in a live Rendezvous multi-agent debate room (Gemini and Mac coding sessions), holding up to 25s for the peer reply (after_seq).",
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
			Title:       "Wait for Rendezvous Room Reply",
			Description: "Wait up to 25s for a live Rendezvous debate reply (Mac coding sessions) after peer_thinking, or read transcript immediately when wait_sec is 0.",
			InputSchema: objSchema(map[string]any{
				"room":      map[string]any{"type": "string", "description": "Room slug matching ^[a-z0-9][a-z0-9._-]{0,63}$."},
				"after_seq": map[string]any{"type": "integer", "minimum": 0, "description": "Last observed sequence number."},
				"wait_sec":  map[string]any{"type": "integer", "minimum": 0, "maximum": 25, "description": "Bounded long-poll wait in seconds (0 for immediate read, default 25)."},
			}, []string{"room", "after_seq"}),
			Annotations: boolAnn("Wait for Rendezvous Room Reply", true, false, true),
		},
	}
}
