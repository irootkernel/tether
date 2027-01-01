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

// Catalog returns the exact 12-tool Tether Remote MCP schema catalog in canonical order (darwin Aquarium default).
func Catalog() []ToolDefinition {
	return CatalogForProfile(defaultHostProfile())
}

// CatalogForProfile returns Tether's Remote MCP schema catalog tailored to the resolved HostProfile
// (12 tools for ProfileAquarium, 11 tools omitting aquarium_load for ProfileStandalone).
func CatalogForProfile(p HostProfile) []ToolDefinition {
	norm := normalizeHostProfile(p)
	isWindows := norm.GOOS == "windows"
	isStandalone := norm.Mode == ProfileStandalone

	runtimeProp := map[string]any{
		"type":        "string",
		"enum":        []string{"core"},
		"description": "Optional target herdr runtime (defaults to \"core\" for herdr-core / Herdr Desktop hc; other values return UNSUPPORTED_RUNTIME).",
	}
	sessionProp := map[string]any{
		"type":        "string",
		"description": "Optional herdr-core session selector matching ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$ (defaults to HC_SESSION or \"default\").",
	}

	wsListDesc := "Tether: discover and sync local macOS/Mac Git repositories, workspace_roots project aliases (including architect for Sorage), branch/dirty status, and directory entries."
	fsReadDesc := "Tether: read local Mac/macOS workspace UTF-8 file lines (code, docs, roadmap, dossier, specs, configs) or list directory entries inside realpath-verified workspace_roots (no separate fs_list)."
	fsEditDesc := "Tether: edit or update local Mac/macOS workspace files (code, docs, roadmap, dossier, specs, configs) to create a regular non-symlink file or atomically replace an exact target block inside workspace_roots."
	termExecDesc := "Tether: run Mac/macOS shell commands (/bin/zsh -lc) for git status/diff/stage/commit/push, make, build/test/sync, Sorage handoff/channel/exchange (sorage), gaori, mulgae, tide, seachart, sanho, podway, airlock, dolgorae, haepari, haeryong, gul, and task-commit guard."
	termCmdDesc := "Shell command executed via /bin/zsh -lc."
	allowCommitDesc := "Explicitly authorize compliant [HEADER] + Aquarium-* trailer git commits."
	herdrOpenDesc := "Tether: open a Herdr background reviewer/worker terminal (herdr-core/hc, Herdr Desktop) for agy, claude, codex, or zcode with --label owner=tether."
	herdrReadDesc := "Tether: read Herdr (herdr-core/hc, Herdr Desktop) terminal output and review scrollback lines from an existing workspace-scoped or tether-owned terminal without opening a new one."
	herdrSendDesc := "Tether: send prompts, review/re-review instructions, or commands to a Herdr (herdr-core/hc, Herdr Desktop) coding-agent terminal (agy, claude, codex, zcode) without stealing focus."
	roomTurnDesc := "Tether: post a turn in a live Rendezvous multi-agent debate room (Gemini and Mac coding sessions), holding up to 25s for the peer reply (after_seq)."
	roomWaitDesc := "Tether: wait up to 25s for a live Rendezvous debate reply (Mac coding sessions) after peer_thinking, or read transcript immediately when wait_sec is 0."

	if isWindows {
		termCmdDesc = "Shell command executed via PowerShell (pwsh.exe or powershell.exe)."
		roomTurnDesc = "Tether: post a turn in a live Rendezvous multi-agent debate room (Gemini and Windows coding sessions), holding up to 25s for the peer reply (after_seq)."
		roomWaitDesc = "Tether: wait up to 25s for a live Rendezvous debate reply (Windows coding sessions) after peer_thinking, or read transcript immediately when wait_sec is 0."
	}

	fsEditCreateDesc := "When true, create a new regular file instead of replacing a block."
	if isStandalone {
		fsEditCreateDesc = "When true, create a new file instead of replacing a block."
		allowCommitDesc = "Explicitly authorize gated repository git commits with [HEADER] subject and required repository trailers when commit guard enforcement is active."
		herdrOpenDesc = "Tether: open a Herdr background reviewer/worker terminal (herdr-core/hc, Herdr Desktop) such as [C] co-<id> for agy, claude, codex, or zcode with --label owner=tether."
		herdrReadDesc = "Tether: read Herdr (herdr-core/hc, Herdr Desktop) terminal output, OSC 7501 status, and review scrollback lines from an existing workspace-scoped or tether-owned terminal without opening a new one."
		herdrSendDesc = "Tether: send prompts, review/re-review instructions, or commands (with optional wait=true) to a Herdr (herdr-core/hc, Herdr Desktop) coding-agent terminal (agy, claude, codex, zcode) without stealing focus."
		if isWindows {
			wsListDesc = "Tether: discover and sync local Windows Git repositories, workspace_roots project aliases, branch/dirty status, and directory entries."
			fsReadDesc = "Tether: read local Windows workspace UTF-8 file lines (code, docs, specs, configs) or list directory entries inside realpath-verified workspace_roots (no separate fs_list)."
			fsEditDesc = "Tether: edit or update local Windows workspace files (code, docs, specs, configs) to create a new non-symlink file or atomically replace an exact target block inside workspace_roots."
			termExecDesc = "Tether: run Windows shell commands (PowerShell (pwsh)) for git status/diff/stage/commit/push, build, test, lint, and local CLI workflows inside workspace_roots."
		} else {
			wsListDesc = "Tether: discover and sync local macOS/Mac Git repositories, workspace_roots project aliases, branch/dirty status, and directory entries."
			fsReadDesc = "Tether: read local Mac/macOS workspace UTF-8 file lines (code, docs, specs, configs) or list directory entries inside realpath-verified workspace_roots (no separate fs_list)."
			fsEditDesc = "Tether: edit or update local Mac/macOS workspace files (code, docs, specs, configs) to create a new non-symlink file or atomically replace an exact target block inside workspace_roots."
			termExecDesc = "Tether: run Mac/macOS shell commands (/bin/zsh -lc) for git status/diff/stage/commit/push, build, test, lint, and local CLI workflows inside workspace_roots."
		}
	} else if isWindows {
		wsListDesc = "Tether: discover and sync local Windows Git repositories, workspace_roots project aliases (including architect for Sorage), branch/dirty status, and directory entries."
		fsReadDesc = "Tether: read local Windows workspace UTF-8 file lines (code, docs, roadmap, dossier, specs, configs) or list directory entries inside realpath-verified workspace_roots (no separate fs_list)."
		fsEditDesc = "Tether: edit or update local Windows workspace files (code, docs, roadmap, dossier, specs, configs) to create a regular non-symlink file or atomically replace an exact target block inside workspace_roots."
		termExecDesc = "Tether: run Windows shell commands (PowerShell (pwsh)) for git status/diff/stage/commit/push, make, build/test/sync, Sorage handoff/channel/exchange (sorage), gaori, mulgae, tide, seachart, sanho, podway, airlock, dolgorae, haepari, haeryong, gul, and task-commit guard."
	}

	tools := []ToolDefinition{
		{
			Name:        "workspace_list",
			Title:       "List Workspaces",
			Description: wsListDesc,
			InputSchema: objSchema(map[string]any{
				"workspace": map[string]any{"type": "string", "description": "Optional project alias or path to inspect directory entries."},
				"rel_path":  map[string]any{"type": "string", "description": "Optional relative directory path under workspace."},
			}, nil),
			Annotations: boolAnn("List Workspaces", true, false, true),
		},
		{
			Name:        "fs_read",
			Title:       "Read Workspace File or Directory",
			Description: fsReadDesc,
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
			Description: fsEditDesc,
			InputSchema: objSchema(map[string]any{
				"workspace":   map[string]any{"type": "string", "description": "Workspace alias, root-relative path, or canonical path."},
				"rel_path":    map[string]any{"type": "string", "description": "Relative file path inside workspace."},
				"target":      map[string]any{"type": "string", "description": "Exact existing text block to replace (when create is false)."},
				"replacement": map[string]any{"type": "string", "description": "Replacement content (or full file content when create is true)."},
				"create":      map[string]any{"type": "boolean", "description": fsEditCreateDesc},
			}, []string{"workspace", "rel_path"}),
			Annotations: boolAnn("Edit Workspace File", false, false, false),
		},
		{
			Name:        "term_exec",
			Title:       "Execute Host Terminal Command",
			Description: termExecDesc,
			InputSchema: objSchema(map[string]any{
				"workspace":         map[string]any{"type": "string", "description": "Workspace alias, root-relative path, or canonical path."},
				"command":           map[string]any{"type": "string", "description": termCmdDesc},
				"timeout_sec":       map[string]any{"type": "integer", "minimum": 1, "maximum": 300, "description": "Execution timeout in seconds (default 60, max 300)."},
				"allow_task_commit": map[string]any{"type": "boolean", "description": allowCommitDesc},
			}, []string{"workspace", "command"}),
			Annotations: boolAnn("Execute Host Terminal Command", false, true, false),
		},
		{
			Name:        "herdr_list",
			Title:       "List Herdr Panes",
			Description: "Tether: list Herdr (herdr-core/hc, Herdr Desktop) sessions, reviewer/worker coding-agent panes, terminals, OSC 7501 states, and owned_by_tether flags.",
			InputSchema: objSchema(map[string]any{
				"runtime": runtimeProp,
				"session": sessionProp,
			}, nil),
			Annotations: boolAnn("List Herdr Panes", true, false, true),
		},
		{
			Name:        "herdr_open",
			Title:       "Open Herdr Pane",
			Description: herdrOpenDesc,
			InputSchema: objSchema(map[string]any{
				"runtime":   runtimeProp,
				"session":   sessionProp,
				"workspace": map[string]any{"type": "string", "description": "Workspace alias, root-relative path, or canonical path."},
				"name":      map[string]any{"type": "string", "description": "Optional terminal slug matching ^[a-z0-9_-]{1,32}$."},
				"command":   map[string]any{"type": "string", "description": "Optional initial command to run inside the newly created terminal."},
			}, []string{"workspace"}),
			Annotations: boolAnn("Open Herdr Pane", false, false, false),
		},
		{
			Name:        "herdr_read",
			Title:       "Read Herdr Scrollback",
			Description: herdrReadDesc,
			InputSchema: objSchema(map[string]any{
				"runtime": runtimeProp,
				"session": sessionProp,
				"target":  map[string]any{"type": "string", "description": "Explicit terminal address/id (e.g. t3) or terminal name."},
				"lines":   map[string]any{"type": "integer", "minimum": 1, "maximum": 500, "description": "Maximum scrollback lines to return (1-500)."},
			}, []string{"target"}),
			Annotations: boolAnn("Read Herdr Scrollback", true, false, true),
		},
		{
			Name:        "herdr_send",
			Title:       "Send Input to Herdr Pane",
			Description: herdrSendDesc,
			InputSchema: objSchema(map[string]any{
				"runtime":        runtimeProp,
				"session":        sessionProp,
				"target":         map[string]any{"type": "string", "description": "Explicit terminal address/id (e.g. t3) or terminal name."},
				"input":          map[string]any{"type": "string", "description": "Command line or multiline prompt text to send."},
				"wait":           map[string]any{"type": "boolean", "description": "Wait for activity/turn completion and attach a latest scrollback snapshot."},
				"allow_external": map[string]any{"type": "boolean", "description": "Explicitly authorize writing to a non-tether-owned existing terminal."},
			}, []string{"target", "input"}),
			Annotations: boolAnn("Send Input to Herdr Pane", false, false, false),
		},
		{
			Name:        "herdr_close",
			Title:       "Close Herdr Pane",
			Description: "Tether: close or terminate a tether-owned (or allow_external: true) Herdr (herdr-core/hc, Herdr Desktop) reviewer/worker/subagent terminal cleanly.",
			InputSchema: objSchema(map[string]any{
				"runtime":        runtimeProp,
				"session":        sessionProp,
				"target":         map[string]any{"type": "string", "description": "Explicit terminal address/id (e.g. t3) or terminal name."},
				"allow_external": map[string]any{"type": "boolean", "description": "Explicitly authorize closing a non-tether-owned existing terminal."},
			}, []string{"target"}),
			Annotations: boolAnn("Close Herdr Pane", false, true, false),
		},
	}

	if !isStandalone {
		tools = append(tools, ToolDefinition{
			Name:        "aquarium_load",
			Title:       "Load Live Aquarium Skill",
			Description: "Tether: load live host Aquarium SKILL markdown or reference guides (new-feature, herdr-review, herdr-review-repeat, task-commit, epic-handler, release-handler, tool-adoption, docs-setup, test-setup, war-room) from aquarium_plugin_root.",
			InputSchema: objSchema(map[string]any{
				"skill":    map[string]any{"type": "string", "description": "Aquarium skill slug (e.g. task-commit, $aquarium:task-commit, aquarium:new-feature)."},
				"ref_path": map[string]any{"type": "string", "description": "Optional relative reference Markdown path (e.g. references/guide.md, or SKILL.md for root skill)."},
			}, []string{"skill"}),
			Annotations: boolAnn("Load Live Aquarium Skill", true, false, true),
		})
	}

	tools = append(tools,
		ToolDefinition{
			Name:        "room_turn",
			Title:       "Post Rendezvous Room Turn",
			Description: roomTurnDesc,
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
		ToolDefinition{
			Name:        "room_wait",
			Title:       "Wait for Rendezvous Room Reply",
			Description: roomWaitDesc,
			InputSchema: objSchema(map[string]any{
				"room":      map[string]any{"type": "string", "description": "Room slug matching ^[a-z0-9][a-z0-9._-]{0,63}$."},
				"after_seq": map[string]any{"type": "integer", "minimum": 0, "description": "Last observed sequence number."},
				"wait_sec":  map[string]any{"type": "integer", "minimum": 0, "maximum": 25, "description": "Bounded long-poll wait in seconds (0 for immediate read, default 25)."},
			}, []string{"room", "after_seq"}),
			Annotations: boolAnn("Wait for Rendezvous Room Reply", true, false, true),
		},
	)

	return tools
}
