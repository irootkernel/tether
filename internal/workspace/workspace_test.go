package workspace_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/workspace"
)

func assertDomainErrCode(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected domain.Error %q, got nil", wantCode)
	}
	de, ok := domain.AsError(err)
	if !ok || de.Code != wantCode {
		t.Fatalf("expected domain.Error %q, got %v", wantCode, err)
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

func TestTwoTierContainmentAliasesSymlinkEscapeHotPathZeroDirtyProbeAndTTLCache(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Empty workspace_roots fails closed with WORKSPACE_NOT_CONFIGURED.
	emptyMgr := workspace.NewManager(func() (config.Config, error) {
		return config.Default(), nil
	}, nil, nil)
	emptyMgr.SetDirtyProbe(func(context.Context, string) bool { return false })
	_, err := emptyMgr.ListWorkspaces(ctx, workspace.ListWorkspacesInput{})
	assertDomainErrCode(t, err, "WORKSPACE_NOT_CONFIGURED")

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

	now := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	dirtyProbeCount := 0
	mgr := workspace.NewManager(func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = wsRoot
		return cfg, nil
	}, nil, nil)
	mgr.SetClock(func() time.Time { return now })
	mgr.SetDirtyProbe(func(context.Context, string) bool {
		dirtyProbeCount++
		return false
	})

	// Ambiguous duplicate short alias returns WORKSPACE_ALIAS_AMBIGUOUS, while root-relative path resolves cleanly.
	_, err = mgr.FSRead(ctx, workspace.FSReadInput{Workspace: "shared"})
	assertDomainErrCode(t, err, "WORKSPACE_ALIAS_AMBIGUOUS")

	if _, err := mgr.FSRead(ctx, workspace.FSReadInput{Workspace: "team-a/shared"}); err != nil {
		t.Fatalf("root-relative workspace resolution failed: %v", err)
	}

	// fs_edit create + atomic block edit via short alias "tether" MUST trigger 0 dirtyProbe calls!
	_, err = mgr.FSEdit(ctx, workspace.FSEditInput{
		Workspace:   "tether",
		RelPath:     "pkg/hello.go",
		Replacement: "package pkg\n\nfunc Greet() string {\n\treturn \"v1\"\n}\n",
		Create:      true,
	})
	if err != nil {
		t.Fatalf("fs_edit create failed: %v", err)
	}
	if dirtyProbeCount != 0 {
		t.Fatalf("expected 0 dirtyProbe calls across FSRead/FSEdit alias resolution, got %d", dirtyProbeCount)
	}

	// Duplicate create fails closed.
	_, err = mgr.FSEdit(ctx, workspace.FSEditInput{
		Workspace:   "tether",
		RelPath:     "pkg/hello.go",
		Replacement: "overwrite",
		Create:      true,
	})
	assertDomainErrCode(t, err, "FS_ALREADY_EXISTS")

	// Atomic single-block edit succeeds.
	_, err = mgr.FSEdit(ctx, workspace.FSEditInput{
		Workspace:   "tether",
		RelPath:     "pkg/hello.go",
		Target:      "return \"v1\"",
		Replacement: "return \"v2\"",
	})
	if err != nil {
		t.Fatalf("fs_edit block replacement failed: %v", err)
	}

	readOut, err := mgr.FSRead(ctx, workspace.FSReadInput{
		Workspace: "tether",
		RelPath:   "pkg/hello.go",
		StartLine: 3,
		EndLine:   5,
	})
	if err != nil {
		t.Fatalf("fs_read line range failed: %v", err)
	}
	if readOut.Content != "func Greet() string {\n\treturn \"v2\"\n}\n" {
		t.Fatalf("unexpected sliced content: %q", readOut.Content)
	}
	if dirtyProbeCount != 0 {
		t.Fatalf("expected 0 dirtyProbe calls before ListWorkspaces, got %d", dirtyProbeCount)
	}

	// ListWorkspaces enriches all 3 repositories with dirtyProbe.
	listOut, err := mgr.ListWorkspaces(ctx, workspace.ListWorkspacesInput{})
	if err != nil {
		t.Fatalf("ListWorkspaces failed: %v", err)
	}
	if len(listOut.Projects) != 3 || dirtyProbeCount != 3 {
		t.Fatalf("expected 3 discovered projects and 3 dirtyProbe calls, got len=%d probes=%d", len(listOut.Projects), dirtyProbeCount)
	}

	// Verify 2s TTL alias cache: creating a new repo while cache is warm keeps cached snapshot until TTL expires.
	repoNew := filepath.Join(wsRoot, "aquarium-tools", "seachart")
	makeFakeGitRepo(t, repoNew, "main")
	roots, _, err := mgr.CanonicalRoots()
	if err != nil {
		t.Fatalf("CanonicalRoots: %v", err)
	}
	warmLocs, err := mgr.DiscoverProjectPaths(roots)
	if err != nil || len(warmLocs) != 3 {
		t.Fatalf("expected warm TTL cache to return 3 cached locations, got %d (err=%v)", len(warmLocs), err)
	}
	now = now.Add(3 * time.Second)
	refreshedLocs, err := mgr.DiscoverProjectPaths(roots)
	if err != nil || len(refreshedLocs) != 4 {
		t.Fatalf("expected expired TTL cache to discover 4 locations, got %d (err=%v)", len(refreshedLocs), err)
	}

	// `..` traversal and symlink escape attempts fail closed with WORKSPACE_OUTSIDE_ROOTS.
	_, err = mgr.FSRead(ctx, workspace.FSReadInput{Workspace: "tether", RelPath: "../../../outside/secret.txt"})
	assertDomainErrCode(t, err, "WORKSPACE_OUTSIDE_ROOTS")

	escapeLink := filepath.Join(repoTether, "escape.txt")
	if err := os.Symlink(outsideSecret, escapeLink); err != nil {
		t.Fatalf("create symlink: %v", err)
	}
	_, err = mgr.FSRead(ctx, workspace.FSReadInput{Workspace: "tether", RelPath: "escape.txt"})
	assertDomainErrCode(t, err, "WORKSPACE_OUTSIDE_ROOTS")

	_, err = mgr.FSEdit(ctx, workspace.FSEditInput{
		Workspace:   "tether",
		RelPath:     "escape.txt",
		Target:      "top-secret",
		Replacement: "pwned",
	})
	assertDomainErrCode(t, err, "WORKSPACE_OUTSIDE_ROOTS")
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
	mgr.SetDirtyProbe(func(context.Context, string) bool {
		t.Fatalf("dirtyProbe must not execute during TermExec or AquariumLoad")
		return false
	})

	var lastReq workspace.ExecRequest
	mgr.SetCommandRunner(func(_ context.Context, req workspace.ExecRequest) (workspace.ExecResult, error) {
		lastReq = req
		return workspace.ExecResult{ExitCode: 0, Stdout: "ok\n"}, nil
	})

	// 1. Quoted mention of "git commit" in echo is NOT blocked.
	if _, err := mgr.TermExec(ctx, workspace.TermExecInput{Workspace: "roadmap-app", Command: `echo "git commit test"`}); err != nil {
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
		_, err := mgr.TermExec(ctx, workspace.TermExecInput{
			Workspace: "roadmap-app",
			Command:   blockedCmd,
		})
		assertDomainErrCode(t, err, "COMMIT_GATE_DENIED")
	}

	// 3. Even with allow_task_commit=true, missing Aquarium trailers or primary IDs in subject fail closed.
	_, err := mgr.TermExec(ctx, workspace.TermExecInput{
		Workspace:       "roadmap-app",
		AllowTaskCommit: true,
		Command:         `git commit -m "[FEAT] TASK-008 bad subject"`,
	})
	assertDomainErrCode(t, err, "COMMIT_GATE_DENIED")

	// 4. Compliant allow_task_commit=true with [HEADER] + ordered Aquarium-* trailers succeeds and sets AQUARIUM_COMMIT_GATE.
	compliantCmd := "git commit -F - << 'EOF'\n[FEAT] Add compliant roadmap feature\n\nAquarium-Workflow: aquarium:task-commit\nAquarium-Epic: EPIC-003\nAquarium-Task: TASK-008\nEOF"
	if _, err := mgr.TermExec(ctx, workspace.TermExecInput{
		Workspace:       "roadmap-app",
		AllowTaskCommit: true,
		Command:         compliantCmd,
	}); err != nil {
		t.Fatalf("compliant task-commit failed unexpectedly: %v", err)
	}
	if !strings.Contains(strings.Join(lastReq.Env, "\n"), "AQUARIUM_COMMIT_GATE=task-commit-v1") {
		t.Fatalf("expected AQUARIUM_COMMIT_GATE=task-commit-v1 on authorized commit")
	}

	// 5. Non-roadmap repository permits ordinary git commit without allow_task_commit.
	if _, err := mgr.TermExec(ctx, workspace.TermExecInput{
		Workspace: "plain-app",
		Command:   `git commit -m "chore: normal repo"`,
	}); err != nil {
		t.Fatalf("non-roadmap repo git commit should be permitted: %v", err)
	}

	// 6. aquarium_load reads SKILL.md, skill-local references/*.md, and shared references/*.md while blocking symlinks and escapes.
	skillRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit"})
	if err != nil || !strings.Contains(skillRes.Content, "# Task Commit Skill") {
		t.Fatalf("aquarium_load SKILL.md failed: res=%#v err=%v", skillRes, err)
	}
	refRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit", RefPath: "references/trailers.md"})
	if err != nil || !strings.Contains(refRes.Content, "# Trailers Ref") {
		t.Fatalf("aquarium_load skill ref failed: res=%#v err=%v", refRes, err)
	}
	sharedRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit", RefPath: "references/shared-rules.md"})
	if err != nil || !strings.Contains(sharedRes.Content, "# Shared Rules") {
		t.Fatalf("aquarium_load shared ref failed: res=%#v err=%v", sharedRes, err)
	}

	_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "../escape"})
	assertDomainErrCode(t, err, "AQUARIUM_INVALID_SKILL")

	_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit", RefPath: "references/../SKILL.md"})
	assertDomainErrCode(t, err, "AQUARIUM_INVALID_REF_PATH")

	_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit", RefPath: "references/escape.md"})
	assertDomainErrCode(t, err, "AQUARIUM_UNSAFE_PATH")
}

func TestOverlappingNestedWorkspaceRootsDeduplicateRepositories(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	sandbox := t.TempDir()
	topRoot := filepath.Join(sandbox, "vol")
	midRoot := filepath.Join(topRoot, "org")
	childArchitect := filepath.Join(midRoot, "agents", "architect")
	childTether := filepath.Join(midRoot, "tools", "tether")
	siblingRoot := filepath.Join(sandbox, "workspace")
	siblingApp := filepath.Join(siblingRoot, "demo-app")

	makeFakeGitRepo(t, childArchitect, "main")
	makeFakeGitRepo(t, childTether, "main")
	makeFakeGitRepo(t, siblingApp, "main")
	_ = os.WriteFile(filepath.Join(childArchitect, "README.md"), []byte("# Architect\n"), 0o644)
	_ = os.WriteFile(filepath.Join(childTether, "README.md"), []byte("# Tether\n"), 0o644)

	// Configure overlapping ancestor + descendant roots (childArchitect, midRoot, topRoot) plus siblingRoot.
	mgr := workspace.NewManager(func() (config.Config, error) {
		cfg := config.Default()
		cfg.WorkspaceRoots = strings.Join([]string{childArchitect, midRoot, siblingRoot, topRoot}, ", ")
		return cfg, nil
	}, nil, nil)
	mgr.SetDirtyProbe(func(context.Context, string) bool { return false })

	listOut, err := mgr.ListWorkspaces(ctx, workspace.ListWorkspacesInput{})
	if err != nil {
		t.Fatalf("ListWorkspaces with overlapping roots failed: %v", err)
	}
	if len(listOut.Projects) != 3 {
		t.Fatalf("expected 3 deduplicated projects across overlapping roots, got %d: %#v", len(listOut.Projects), listOut.Projects)
	}
	for _, p := range listOut.Projects {
		if p.Ambiguous {
			t.Fatalf("deduplicated project %q must NOT be marked ambiguous: %#v", p.Slug, p)
		}
	}

	// Short aliases "architect" and "tether" resolve cleanly without false WORKSPACE_ALIAS_AMBIGUOUS!
	for _, alias := range []string{"architect", "tether"} {
		res, readErr := mgr.FSRead(ctx, workspace.FSReadInput{Workspace: alias, RelPath: "README.md"})
		if readErr != nil || res.Content == "" {
			t.Fatalf("FSRead via short alias %q failed under overlapping roots: %v", alias, readErr)
		}
	}
}
