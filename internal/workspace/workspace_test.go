package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tether/internal/config"
	"tether/internal/mcp"
	"tether/internal/workspace"
)

func assertToolErrCode(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected ToolError %q, got nil", wantCode)
	}
	var te *mcp.ToolError
	if !errors.As(err, &te) || te.Code != wantCode {
		t.Fatalf("expected ToolError %q, got %v", wantCode, err)
	}
}

func makeFakeGitRepo(t *testing.T, dir, branch string) {
	t.Helper()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/"+branch+"\n"), 0o644); err != nil {
		t.Fatalf("write HEAD: %v", err)
	}
}

func TestTwoTierContainmentAliasesSymlinkEscapeAndAtomicFSEdit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Empty workspace_roots fails closed with WORKSPACE_NOT_CONFIGURED.
	emptyMgr := workspace.NewManager(func() (config.Config, error) {
		return config.Default(), nil
	}, nil, nil)
	emptyMgr.SetDirtyProbe(func(context.Context, string) bool { return false })
	_, err := emptyMgr.HandleWorkspaceList(ctx, json.RawMessage(`{}`))
	assertToolErrCode(t, err, "WORKSPACE_NOT_CONFIGURED")

	// Set up workspace root and an outside directory to test symlink escapes.
	sandbox := t.TempDir()
	wsRoot := filepath.Join(sandbox, "roots", "main")
	outsideDir := filepath.Join(sandbox, "outside")
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}
	outsideSecret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("top-secret\n"), 0o600); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}

	repoTether := filepath.Join(wsRoot, "aquarium-tools", "tether")
	repoDupA := filepath.Join(wsRoot, "team-a", "shared")
	repoDupB := filepath.Join(wsRoot, "team-b", "shared")
	makeFakeGitRepo(t, repoTether, "main")
	makeFakeGitRepo(t, repoDupA, "feat/a")
	makeFakeGitRepo(t, repoDupB, "feat/b")

	mgr := workspace.NewManager(func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		return cfg, nil
	}, nil, nil)
	mgr.SetDirtyProbe(func(context.Context, string) bool { return false })

	// 1. workspace_list discovers unique and duplicate Git repositories without subprocesses.
	listOut, err := mgr.HandleWorkspaceList(ctx, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("HandleWorkspaceList failed: %v", err)
	}
	listMap := listOut.(map[string]any)
	projects := listMap["projects"].([]workspace.ProjectInfo)
	if len(projects) != 3 {
		t.Fatalf("expected 3 discovered projects, got %#v", projects)
	}

	// Ambiguous duplicate short alias returns WORKSPACE_ALIAS_AMBIGUOUS, while root-relative path resolves cleanly.
	_, err = mgr.HandleFSRead(ctx, json.RawMessage(`{"workspace":"shared"}`))
	assertToolErrCode(t, err, "WORKSPACE_ALIAS_AMBIGUOUS")

	if _, err := mgr.HandleFSRead(ctx, json.RawMessage(`{"workspace":"team-a/shared"}`)); err != nil {
		t.Fatalf("root-relative workspace resolution failed: %v", err)
	}

	// 2. fs_edit create + atomic block edit + ambiguous/missing block refusals via short alias "tether".
	_, err = mgr.HandleFSEdit(ctx, json.RawMessage(`{
		"workspace": "tether",
		"rel_path": "pkg/hello.go",
		"replacement": "package pkg\n\nfunc Greet() string {\n\treturn \"v1\"\n}\n",
		"create": true
	}`))
	if err != nil {
		t.Fatalf("fs_edit create failed: %v", err)
	}

	// Duplicate create fails closed.
	_, err = mgr.HandleFSEdit(ctx, json.RawMessage(`{
		"workspace": "tether",
		"rel_path": "pkg/hello.go",
		"replacement": "overwrite",
		"create": true
	}`))
	assertToolErrCode(t, err, "FS_ALREADY_EXISTS")

	// Atomic single-block edit succeeds.
	_, err = mgr.HandleFSEdit(ctx, json.RawMessage(`{
		"workspace": "tether",
		"rel_path": "pkg/hello.go",
		"target": "return \"v1\"",
		"replacement": "return \"v2\""
	}`))
	if err != nil {
		t.Fatalf("fs_edit block replacement failed: %v", err)
	}

	readOut, err := mgr.HandleFSRead(ctx, json.RawMessage(`{
		"workspace": "tether",
		"rel_path": "pkg/hello.go",
		"start_line": 3,
		"end_line": 5
	}`))
	if err != nil {
		t.Fatalf("fs_read line range failed: %v", err)
	}
	readMap := readOut.(map[string]any)
	if got := readMap["content"].(string); got != "func Greet() string {\n\treturn \"v2\"\n}\n" {
		t.Fatalf("unexpected sliced content: %q", got)
	}

	// 3. `..` traversal and symlink escape attempts fail closed with WORKSPACE_OUTSIDE_ROOTS.
	_, err = mgr.HandleFSRead(ctx, json.RawMessage(`{"workspace":"tether","rel_path":"../../../outside/secret.txt"}`))
	assertToolErrCode(t, err, "WORKSPACE_OUTSIDE_ROOTS")

	escapeLink := filepath.Join(repoTether, "escape.txt")
	if err := os.Symlink(outsideSecret, escapeLink); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	_, err = mgr.HandleFSRead(ctx, json.RawMessage(`{"workspace":"tether","rel_path":"escape.txt"}`))
	assertToolErrCode(t, err, "WORKSPACE_OUTSIDE_ROOTS")

	_, err = mgr.HandleFSEdit(ctx, json.RawMessage(`{
		"workspace": "tether",
		"rel_path": "escape.txt",
		"target": "top-secret",
		"replacement": "pwned"
	}`))
	assertToolErrCode(t, err, "WORKSPACE_OUTSIDE_ROOTS")
}

func TestTermExecCommitGateAndAquariumLoadInMemory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	sandbox := t.TempDir()
	wsRoot := filepath.Join(sandbox, "ws")
	roadmapRepo := filepath.Join(wsRoot, "roadmap-app")
	plainRepo := filepath.Join(wsRoot, "plain-app")
	makeFakeGitRepo(t, roadmapRepo, "main")
	makeFakeGitRepo(t, plainRepo, "main")

	if err := os.MkdirAll(filepath.Join(roadmapRepo, "docs", "roadmap"), 0o755); err != nil {
		t.Fatalf("mkdir docs/roadmap: %v", err)
	}
	if err := os.WriteFile(filepath.Join(roadmapRepo, "docs", "roadmap", "README.md"), []byte("# Roadmap\n"), 0o644); err != nil {
		t.Fatalf("write roadmap README: %v", err)
	}

	// Set up mock Aquarium plugin directory.
	aqRoot := filepath.Join(sandbox, "plugins", "aquarium")
	taskCommitDir := filepath.Join(aqRoot, "skills", "task-commit", "references")
	sharedRefDir := filepath.Join(aqRoot, "references")
	if err := os.MkdirAll(taskCommitDir, 0o755); err != nil {
		t.Fatalf("mkdir task-commit: %v", err)
	}
	if err := os.MkdirAll(sharedRefDir, 0o755); err != nil {
		t.Fatalf("mkdir shared refs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(aqRoot, "skills", "task-commit", "SKILL.md"), []byte("# Task Commit Skill\n"), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(taskCommitDir, "trailers.md"), []byte("# Trailers Ref\n"), 0o644); err != nil {
		t.Fatalf("write trailers.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sharedRefDir, "shared-rules.md"), []byte("# Shared Rules\n"), 0o644); err != nil {
		t.Fatalf("write shared-rules.md: %v", err)
	}
	outsideFile := filepath.Join(sandbox, "secret.md")
	_ = os.WriteFile(outsideFile, []byte("secret"), 0o600)
	_ = os.Symlink(outsideFile, filepath.Join(taskCommitDir, "escape.md"))

	mgr := workspace.NewManager(func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		cfg.AquariumPluginRoot = aqRoot
		return cfg, nil
	}, nil, func() (string, error) { return "/Users/tester", nil })
	mgr.SetDirtyProbe(func(context.Context, string) bool { return false })

	var lastReq workspace.ExecRequest
	mgr.SetCommandRunner(func(_ context.Context, req workspace.ExecRequest) (workspace.ExecResult, error) {
		lastReq = req
		return workspace.ExecResult{ExitCode: 0, Stdout: "ok\n"}, nil
	})

	// 1. Quoted mention of "git commit" in echo is NOT blocked.
	if _, err := mgr.HandleTermExec(ctx, json.RawMessage(`{"workspace":"roadmap-app","command":"echo \"git commit test\""}`)); err != nil {
		t.Fatalf("echo mentioning git commit should succeed: %v", err)
	}
	envJoined := strings.Join(lastReq.Env, "\n")
	if !strings.Contains(envJoined, "/Users/tester/.local/share/mise/shims") {
		t.Fatalf("expected mise shims in term_exec PATH: %s", envJoined)
	}

	// 2. Unauthorized raw `git commit` inside roadmap repo fails closed with COMMIT_GATE_DENIED.
	for _, blockedCmd := range []string{
		`git commit -m "wip"`,
		`git -C . --no-pager commit -am "[FEAT] Missing trailers"`,
		`make test && git commit -m "[FEAT] Missing allow_task_commit"`,
	} {
		payload, _ := json.Marshal(map[string]any{
			"workspace": "roadmap-app",
			"command":   blockedCmd,
		})
		_, err := mgr.HandleTermExec(ctx, payload)
		assertToolErrCode(t, err, "COMMIT_GATE_DENIED")
	}

	// 3. Even with allow_task_commit=true, missing Aquarium trailers or primary IDs in subject fail closed.
	badTrailers, _ := json.Marshal(map[string]any{
		"workspace":         "roadmap-app",
		"allow_task_commit": true,
		"command":           `git commit -m "[FEAT] TASK-008 bad subject"`,
	})
	_, err := mgr.HandleTermExec(ctx, badTrailers)
	assertToolErrCode(t, err, "COMMIT_GATE_DENIED")

	// 4. Compliant allow_task_commit=true with [HEADER] + ordered Aquarium-* trailers succeeds and sets AQUARIUM_COMMIT_GATE.
	compliantCmd := "git commit -F - << 'EOF'\n[FEAT] Add compliant roadmap feature\n\nAquarium-Workflow: aquarium:task-commit\nAquarium-Epic: EPIC-003\nAquarium-Task: TASK-008\nEOF"
	goodCommit, _ := json.Marshal(map[string]any{
		"workspace":         "roadmap-app",
		"allow_task_commit": true,
		"command":           compliantCmd,
	})
	if _, err := mgr.HandleTermExec(ctx, goodCommit); err != nil {
		t.Fatalf("compliant task-commit failed unexpectedly: %v", err)
	}
	if !strings.Contains(strings.Join(lastReq.Env, "\n"), "AQUARIUM_COMMIT_GATE=task-commit-v1") {
		t.Fatalf("expected AQUARIUM_COMMIT_GATE=task-commit-v1 on authorized commit")
	}

	// 5. Non-roadmap repository permits ordinary git commit without allow_task_commit.
	if _, err := mgr.HandleTermExec(ctx, json.RawMessage(`{"workspace":"plain-app","command":"git commit -m \"chore: normal repo\""}`)); err != nil {
		t.Fatalf("non-roadmap repo git commit should be permitted: %v", err)
	}

	// 6. aquarium_load reads SKILL.md, skill-local references/*.md, and shared references/*.md while blocking symlinks and escapes.
	skillRes, err := mgr.HandleAquariumLoad(ctx, json.RawMessage(`{"skill":"task-commit"}`))
	if err != nil || !strings.Contains(skillRes.(map[string]any)["content"].(string), "# Task Commit Skill") {
		t.Fatalf("aquarium_load SKILL.md failed: res=%#v err=%v", skillRes, err)
	}
	refRes, err := mgr.HandleAquariumLoad(ctx, json.RawMessage(`{"skill":"task-commit","ref_path":"references/trailers.md"}`))
	if err != nil || !strings.Contains(refRes.(map[string]any)["content"].(string), "# Trailers Ref") {
		t.Fatalf("aquarium_load skill ref failed: res=%#v err=%v", refRes, err)
	}
	sharedRes, err := mgr.HandleAquariumLoad(ctx, json.RawMessage(`{"skill":"task-commit","ref_path":"references/shared-rules.md"}`))
	if err != nil || !strings.Contains(sharedRes.(map[string]any)["content"].(string), "# Shared Rules") {
		t.Fatalf("aquarium_load shared ref failed: res=%#v err=%v", sharedRes, err)
	}

	_, err = mgr.HandleAquariumLoad(ctx, json.RawMessage(`{"skill":"../escape"}`))
	assertToolErrCode(t, err, "AQUARIUM_INVALID_SKILL")

	_, err = mgr.HandleAquariumLoad(ctx, json.RawMessage(`{"skill":"task-commit","ref_path":"references/../SKILL.md"}`))
	assertToolErrCode(t, err, "AQUARIUM_INVALID_REF_PATH")

	_, err = mgr.HandleAquariumLoad(ctx, json.RawMessage(`{"skill":"task-commit","ref_path":"references/escape.md"}`))
	assertToolErrCode(t, err, "AQUARIUM_UNSAFE_PATH")
}
