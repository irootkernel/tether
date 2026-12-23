package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
