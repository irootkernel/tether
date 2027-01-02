package workspace_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"tether/internal/config"
	"tether/internal/domain"
	"tether/internal/workspace"
)

func TestWorkspace(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Internal Workspace Suite")
}

func assertDomainErrCode(err error, wantCode string) {
	GinkgoHelper()
	Expect(err).To(HaveOccurred())
	de, ok := domain.AsError(err)
	Expect(ok).To(BeTrue(), "expected *domain.Error %q, got %v", wantCode, err)
	Expect(de.Code).To(Equal(wantCode))
}

func makeFakeGitRepo(dir, branch string) {
	GinkgoHelper()
	gitDir := filepath.Join(dir, ".git")
	Expect(os.MkdirAll(gitDir, 0o755)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/"+branch+"\n"), 0o644)).To(Succeed())
}

var _ = Describe("Two-tier workspace containment, task-commit guard, and Aquarium loader", func() {
	It("enforces realpath containment, short alias TTL caching, atomic edits, and symlink escape refusal", func() {
		ctx := context.Background()

		emptyMgr := workspace.NewManager(func() (config.Config, error) {
			return config.Default(), nil
		}, nil, nil)
		emptyMgr.SetDirtyProbe(func(context.Context, string) bool { return false })
		_, err := emptyMgr.ListWorkspaces(ctx, workspace.ListWorkspacesInput{})
		assertDomainErrCode(err, "WORKSPACE_NOT_CONFIGURED")

		sandbox := GinkgoT().TempDir()
		wsRoot := filepath.Join(sandbox, "roots", "main")
		outsideDir := filepath.Join(sandbox, "outside")
		Expect(os.MkdirAll(outsideDir, 0o755)).To(Succeed())
		outsideSecret := filepath.Join(outsideDir, "secret.txt")
		Expect(os.WriteFile(outsideSecret, []byte("top-secret\n"), 0o600)).To(Succeed())

		repoTether := filepath.Join(wsRoot, "aquarium-tools", "tether")
		repoDupA := filepath.Join(wsRoot, "team-a", "shared")
		repoDupB := filepath.Join(wsRoot, "team-b", "shared")
		makeFakeGitRepo(repoTether, "main")
		makeFakeGitRepo(repoDupA, "feat/a")
		makeFakeGitRepo(repoDupB, "feat/b")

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

		_, err = mgr.FSRead(ctx, workspace.FSReadInput{Workspace: "shared"})
		assertDomainErrCode(err, "WORKSPACE_ALIAS_AMBIGUOUS")

		_, err = mgr.FSRead(ctx, workspace.FSReadInput{Workspace: "team-a/shared"})
		Expect(err).NotTo(HaveOccurred())

		_, err = mgr.FSEdit(ctx, workspace.FSEditInput{
			Workspace:   "tether",
			RelPath:     "pkg/hello.go",
			Replacement: "package pkg\n\nfunc Greet() string {\n\treturn \"v1\"\n}\n",
			Create:      true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(dirtyProbeCount).To(Equal(0))

		_, err = mgr.FSEdit(ctx, workspace.FSEditInput{
			Workspace:   "tether",
			RelPath:     "pkg/hello.go",
			Replacement: "overwrite",
			Create:      true,
		})
		assertDomainErrCode(err, "FS_ALREADY_EXISTS")

		_, err = mgr.FSEdit(ctx, workspace.FSEditInput{
			Workspace:   "tether",
			RelPath:     "pkg/hello.go",
			Target:      "return \"v1\"",
			Replacement: "return \"v2\"",
		})
		Expect(err).NotTo(HaveOccurred())

		readOut, err := mgr.FSRead(ctx, workspace.FSReadInput{
			Workspace: "tether",
			RelPath:   "pkg/hello.go",
			StartLine: 3,
			EndLine:   5,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(readOut.Content).To(Equal("func Greet() string {\n\treturn \"v2\"\n}\n"))
		Expect(dirtyProbeCount).To(Equal(0))

		listOut, err := mgr.ListWorkspaces(ctx, workspace.ListWorkspacesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(listOut.Projects).To(HaveLen(3))
		Expect(dirtyProbeCount).To(Equal(3))

		repoNew := filepath.Join(wsRoot, "aquarium-tools", "seachart")
		makeFakeGitRepo(repoNew, "main")
		roots, _, err := mgr.CanonicalRoots()
		Expect(err).NotTo(HaveOccurred())
		warmLocs, err := mgr.DiscoverProjectPaths(roots)
		Expect(err).NotTo(HaveOccurred())
		Expect(warmLocs).To(HaveLen(3))

		now = now.Add(3 * time.Second)
		refreshedLocs, err := mgr.DiscoverProjectPaths(roots)
		Expect(err).NotTo(HaveOccurred())
		Expect(refreshedLocs).To(HaveLen(4))

		_, err = mgr.FSRead(ctx, workspace.FSReadInput{Workspace: "tether", RelPath: "../../../outside/secret.txt"})
		assertDomainErrCode(err, "WORKSPACE_OUTSIDE_ROOTS")

		escapeLink := filepath.Join(repoTether, "escape.txt")
		symErr := os.Symlink(outsideSecret, escapeLink)
		if runtime.GOOS != "windows" {
			Expect(symErr).NotTo(HaveOccurred())
		}
		if symErr == nil {
			_, err = mgr.FSRead(ctx, workspace.FSReadInput{Workspace: "tether", RelPath: "escape.txt"})
			assertDomainErrCode(err, "WORKSPACE_OUTSIDE_ROOTS")

			_, err = mgr.FSEdit(ctx, workspace.FSEditInput{
				Workspace:   "tether",
				RelPath:     "escape.txt",
				Target:      "top-secret",
				Replacement: "pwned",
			})
			assertDomainErrCode(err, "WORKSPACE_OUTSIDE_ROOTS")
		}
	})

	It("enforces the roadmap task-commit guard and loads live Aquarium skills in-memory", func() {
		ctx := context.Background()

		sandbox := GinkgoT().TempDir()
		wsRoot := filepath.Join(sandbox, "ws")
		roadmapRepo := filepath.Join(wsRoot, "roadmap-app")
		plainRepo := filepath.Join(wsRoot, "plain-app")
		makeFakeGitRepo(roadmapRepo, "main")
		makeFakeGitRepo(plainRepo, "main")

		Expect(os.MkdirAll(filepath.Join(roadmapRepo, "docs", "roadmap"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(roadmapRepo, "docs", "roadmap", "README.md"), []byte("# Roadmap\n"), 0o644)).To(Succeed())

		aqRoot := filepath.Join(sandbox, "plugins", "aquarium")
		taskCommitDir := filepath.Join(aqRoot, "skills", "task-commit", "references")
		sharedRefDir := filepath.Join(aqRoot, "references")
		Expect(os.MkdirAll(taskCommitDir, 0o755)).To(Succeed())
		Expect(os.MkdirAll(sharedRefDir, 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(aqRoot, "skills", "task-commit", "SKILL.md"), []byte("# Task Commit Skill\n"), 0o644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(taskCommitDir, "trailers.md"), []byte("# Trailers Ref\n"), 0o644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(sharedRefDir, "shared-rules.md"), []byte("# Shared Rules\n"), 0o644)).To(Succeed())
		outsideFile := filepath.Join(sandbox, "secret.md")
		_ = os.WriteFile(outsideFile, []byte("secret"), 0o600)
		escapeRefErr := os.Symlink(outsideFile, filepath.Join(taskCommitDir, "escape.md"))
		if runtime.GOOS != "windows" {
			Expect(escapeRefErr).NotTo(HaveOccurred())
		}

		mockUserHome := "/Users/tester"
		if runtime.GOOS == "windows" {
			mockUserHome = `C:\Users\tester`
		}
		mgr := workspace.NewManager(func() (config.Config, error) {
			cfg := config.Default()
			cfg.WorkspaceRoots = wsRoot
			cfg.AquariumPluginRoot = aqRoot
			return cfg, nil
		}, nil, func() (string, error) { return mockUserHome, nil })
		mgr.SetDirtyProbe(func(context.Context, string) bool {
			Fail("dirtyProbe must not execute during TermExec or AquariumLoad")
			return false
		})

		var lastReq workspace.ExecRequest
		mgr.SetCommandRunner(func(_ context.Context, req workspace.ExecRequest) (workspace.ExecResult, error) {
			lastReq = req
			return workspace.ExecResult{ExitCode: 0, Stdout: "ok\n"}, nil
		})

		_, err := mgr.TermExec(ctx, workspace.TermExecInput{Workspace: "roadmap-app", Command: `echo "git commit test"`})
		Expect(err).NotTo(HaveOccurred())
		envStr := strings.Join(lastReq.Env, "\n")
		if runtime.GOOS != "windows" {
			Expect(envStr).To(ContainSubstring("/Users/tester/.local/share/mise/shims:/Users/tester/.local/bin:/Users/tester/go/bin:/opt/homebrew/bin"))
		} else {
			Expect(strings.ToLower(envStr)).To(ContainSubstring(`c:\users\tester\.local\bin;c:\users\tester\go\bin`))
		}

		for _, blockedCmd := range []string{
			`git commit -m "wip"`,
			`git -C . --no-pager commit -am "[FEAT] Missing trailers"`,
			`make test && git commit -m "[FEAT] Missing allow_task_commit"`,
		} {
			_, err := mgr.TermExec(ctx, workspace.TermExecInput{
				Workspace: "roadmap-app",
				Command:   blockedCmd,
			})
			assertDomainErrCode(err, "COMMIT_GATE_DENIED")
		}

		_, err = mgr.TermExec(ctx, workspace.TermExecInput{
			Workspace:       "roadmap-app",
			AllowTaskCommit: true,
			Command:         `git commit -m "[FEAT] TASK-008 bad subject"`,
		})
		assertDomainErrCode(err, "COMMIT_GATE_DENIED")

		compliantCmd := "git commit -F - << 'EOF'\n[FEAT] Add compliant roadmap feature\n\nAquarium-Workflow: aquarium:task-commit\nAquarium-Epic: EPIC-003\nAquarium-Task: TASK-008\nEOF"
		if runtime.GOOS == "windows" {
			compliantCmd = "@'\n[FEAT] Add compliant roadmap feature\n\nAquarium-Workflow: aquarium:task-commit\nAquarium-Epic: EPIC-003\nAquarium-Task: TASK-008\n'@ | git commit -F -"
		}
		_, err = mgr.TermExec(ctx, workspace.TermExecInput{
			Workspace:       "roadmap-app",
			AllowTaskCommit: true,
			Command:         compliantCmd,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.Join(lastReq.Env, "\n")).To(ContainSubstring("AQUARIUM_COMMIT_GATE=task-commit-v1"))

		_, err = mgr.TermExec(ctx, workspace.TermExecInput{
			Workspace: "plain-app",
			Command:   `git commit -m "chore: normal repo"`,
		})
		Expect(err).NotTo(HaveOccurred())

		skillRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit"})
		Expect(err).NotTo(HaveOccurred())
		Expect(skillRes.Skill).To(Equal("task-commit"))
		Expect(skillRes.RefPath).To(Equal(""))
		Expect(skillRes.Content).To(ContainSubstring("# Task Commit Skill"))
		Expect(skillRes.AvailableRefs).To(Equal([]string{"references/trailers.md"}))

		for _, rawSkill := range []string{"$task-commit", "aquarium:task-commit", " $aquarium:task-commit "} {
			normRes, normErr := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: rawSkill, RefPath: "SKILL.md"})
			Expect(normErr).NotTo(HaveOccurred())
			Expect(normRes.Skill).To(Equal("task-commit"))
			Expect(normRes.RefPath).To(Equal(""))
			Expect(normRes.Content).To(ContainSubstring("# Task Commit Skill"))
			Expect(normRes.AvailableRefs).To(Equal([]string{"references/trailers.md"}))
		}

		refRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit", RefPath: "references/trailers.md"})
		Expect(err).NotTo(HaveOccurred())
		Expect(refRes.Content).To(ContainSubstring("# Trailers Ref"))
		Expect(refRes.AvailableRefs).To(BeEmpty())

		sharedRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit", RefPath: "references/shared-rules.md"})
		Expect(err).NotTo(HaveOccurred())
		Expect(sharedRes.Content).To(ContainSubstring("# Shared Rules"))

		for _, badSkill := range []string{"../escape", "aquarium:", "aquarium:aquarium:task-commit", "aquarium:$task-commit", "$AQUARIUM:task-commit"} {
			_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: badSkill})
			assertDomainErrCode(err, "AQUARIUM_INVALID_SKILL")
		}

		_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit", RefPath: "references/../SKILL.md"})
		assertDomainErrCode(err, "AQUARIUM_INVALID_REF_PATH")

		if escapeRefErr == nil {
			_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "task-commit", RefPath: "references/escape.md"})
			assertDomainErrCode(err, "AQUARIUM_UNSAFE_PATH")
		}

		_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "$aquarium:task-commit", RefPath: "references/missing.md"})
		assertDomainErrCode(err, "AQUARIUM_REF_NOT_FOUND")
		de, ok := domain.AsError(err)
		Expect(ok).To(BeTrue())
		Expect(de.Details).To(HaveKeyWithValue("available_skill_refs", []string{"references/trailers.md"}))
		Expect(de.Details).To(HaveKeyWithValue("available_shared_refs", []string{"references/shared-rules.md"}))
	})

	It("deduplicates repositories across overlapping parent and child workspace_roots", func() {
		ctx := context.Background()

		sandbox := GinkgoT().TempDir()
		topRoot := filepath.Join(sandbox, "vol")
		midRoot := filepath.Join(topRoot, "org")
		childArchitect := filepath.Join(midRoot, "agents", "architect")
		childTether := filepath.Join(midRoot, "tools", "tether")
		siblingRoot := filepath.Join(sandbox, "workspace")
		siblingApp := filepath.Join(siblingRoot, "demo-app")

		makeFakeGitRepo(childArchitect, "main")
		makeFakeGitRepo(childTether, "main")
		makeFakeGitRepo(siblingApp, "main")
		_ = os.WriteFile(filepath.Join(childArchitect, "README.md"), []byte("# Architect\n"), 0o644)
		_ = os.WriteFile(filepath.Join(childTether, "README.md"), []byte("# Tether\n"), 0o644)

		mgr := workspace.NewManager(func() (config.Config, error) {
			cfg := config.Default()
			cfg.WorkspaceRoots = strings.Join([]string{childArchitect, midRoot, siblingRoot, topRoot}, ", ")
			return cfg, nil
		}, nil, nil)
		mgr.SetDirtyProbe(func(context.Context, string) bool { return false })

		listOut, err := mgr.ListWorkspaces(ctx, workspace.ListWorkspacesInput{})
		Expect(err).NotTo(HaveOccurred())
		Expect(listOut.Projects).To(HaveLen(3))
		for _, p := range listOut.Projects {
			Expect(p.Ambiguous).To(BeFalse())
		}

		for _, alias := range []string{"architect", "tether"} {
			res, readErr := mgr.FSRead(ctx, workspace.FSReadInput{Workspace: alias, RelPath: "README.md"})
			Expect(readErr).NotTo(HaveOccurred())
			Expect(res.Content).NotTo(BeEmpty())
		}
	})

	It("resolves allowlisted paired use-tool skills from <userHome>/.agents/skills/ with symlink and isolation guards", func() {
		ctx := context.Background()

		sandbox := GinkgoT().TempDir()
		aqRoot := filepath.Join(sandbox, "plugins", "aquarium")
		Expect(os.MkdirAll(filepath.Join(aqRoot, "skills", "use-gaori"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(aqRoot, "skills", "use-gaori", "SKILL.md"), []byte("# Primary Gaori\n"), 0o644)).To(Succeed())

		mockHome := filepath.Join(sandbox, "home")
		agentsRoot := filepath.Join(mockHome, ".agents", "skills")
		Expect(os.MkdirAll(filepath.Join(agentsRoot, "use-gaori"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "use-gaori", "SKILL.md"), []byte("# Fallback Gaori\n"), 0o644)).To(Succeed())

		Expect(os.MkdirAll(filepath.Join(agentsRoot, "use-seachart", "references"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "use-seachart", "SKILL.md"), []byte("# Fallback Seachart\n"), 0o644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "use-seachart", "references", "cli.md"), []byte("# Seachart CLI\n"), 0o644)).To(Succeed())

		// Shared parent references/ under agentsRoot must NEVER be readable as fallback.
		Expect(os.MkdirAll(filepath.Join(agentsRoot, "references"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "references", "parent.md"), []byte("# Parent Leak\n"), 0o644)).To(Succeed())

		// Exact closed allowlist slug outside use-*.
		Expect(os.MkdirAll(filepath.Join(agentsRoot, "report-channel"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "report-channel", "SKILL.md"), []byte("# Report Channel\n"), 0o644)).To(Succeed())

		// Non-allowlisted skill under agentsRoot must never resolve.
		Expect(os.MkdirAll(filepath.Join(agentsRoot, "private-tool"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "private-tool", "SKILL.md"), []byte("# Private\n"), 0o644)).To(Succeed())

		// Bare "use-" prefix without tool suffix must never resolve.
		Expect(os.MkdirAll(filepath.Join(agentsRoot, "use-"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(agentsRoot, "use-", "SKILL.md"), []byte("# Bare Prefix\n"), 0o644)).To(Succeed())

		envMap := map[string]string{}
		mgr := workspace.NewManager(func() (config.Config, error) {
			cfg := config.Default()
			cfg.AquariumPluginRoot = aqRoot
			return cfg, nil
		}, func(k string) string { return envMap[k] }, func() (string, error) { return mockHome, nil })

		// 1. Primary <aquarium_plugin_root> always wins over agentsRoot fallback.
		primRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-gaori"})
		Expect(err).NotTo(HaveOccurred())
		Expect(primRes.Content).To(ContainSubstring("# Primary Gaori"))

		// 2. Allowlisted use-* and exact paired slugs resolve from <userHome>/.agents/skills/ when missing from primary.
		seaRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "$use-seachart"})
		Expect(err).NotTo(HaveOccurred())
		Expect(seaRes.Skill).To(Equal("use-seachart"))
		Expect(seaRes.Content).To(ContainSubstring("# Fallback Seachart"))
		Expect(seaRes.AvailableRefs).To(Equal([]string{"references/cli.md"}))

		seaRef, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-seachart", RefPath: "references/cli.md"})
		Expect(err).NotTo(HaveOccurred())
		Expect(seaRef.Content).To(ContainSubstring("# Seachart CLI"))

		repRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "aquarium:report-channel"})
		Expect(err).NotTo(HaveOccurred())
		Expect(repRes.Content).To(ContainSubstring("# Report Channel"))

		// 3. No shared parent references/ fallback outside realAgentsSkillDir.
		_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-seachart", RefPath: "references/parent.md"})
		assertDomainErrCode(err, "AQUARIUM_REF_NOT_FOUND")
		de, ok := domain.AsError(err)
		Expect(ok).To(BeTrue())
		Expect(de.Details).To(HaveKeyWithValue("available_skill_refs", []string{"references/cli.md"}))
		Expect(de.Details).To(HaveKeyWithValue("available_shared_refs", []string{}))

		// 4. Non-allowlisted and bare "use-" slugs fail closed with AQUARIUM_SKILL_NOT_FOUND.
		_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "private-tool"})
		assertDomainErrCode(err, "AQUARIUM_SKILL_NOT_FOUND")
		_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-"})
		assertDomainErrCode(err, "AQUARIUM_SKILL_NOT_FOUND")

		// 5. TETHER_IGNORE_LOCAL_CONFIG=1 suppresses default <userHome>/.agents/skills fallback unless TETHER_AGENTS_SKILLS_ROOT is set.
		envMap["TETHER_IGNORE_LOCAL_CONFIG"] = "1"
		_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-seachart"})
		assertDomainErrCode(err, "AQUARIUM_SKILL_NOT_FOUND")

		customAgents := filepath.Join(sandbox, "custom-agents-skills")
		Expect(os.MkdirAll(filepath.Join(customAgents, "use-mulgae"), 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(customAgents, "use-mulgae", "SKILL.md"), []byte("# Custom Mulgae\n"), 0o644)).To(Succeed())
		envMap["TETHER_AGENTS_SKILLS_ROOT"] = customAgents

		mulRes, err := mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-mulgae"})
		Expect(err).NotTo(HaveOccurred())
		Expect(mulRes.Content).To(ContainSubstring("# Custom Mulgae"))

		// 6. Primary AQUARIUM_NOT_FOUND (missing pluginRoot) still falls back cleanly when allowlisted.
		missingAqMgr := workspace.NewManager(func() (config.Config, error) {
			cfg := config.Default()
			cfg.AquariumPluginRoot = filepath.Join(sandbox, "does-not-exist")
			return cfg, nil
		}, func(k string) string { return envMap[k] }, func() (string, error) { return mockHome, nil })
		mulRes2, err := missingAqMgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-mulgae"})
		Expect(err).NotTo(HaveOccurred())
		Expect(mulRes2.Content).To(ContainSubstring("# Custom Mulgae"))
		_, err = missingAqMgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "private-tool"})
		assertDomainErrCode(err, "AQUARIUM_NOT_FOUND")

		// 7. Symlinked skill dir, symlinked root, or symlinked primary root must fail closed with AQUARIUM_UNSAFE_PATH.
		outsideSkill := filepath.Join(sandbox, "outside-skill")
		Expect(os.MkdirAll(outsideSkill, 0o755)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(outsideSkill, "SKILL.md"), []byte("# Escaped\n"), 0o644)).To(Succeed())
		symSkillErr := os.Symlink(outsideSkill, filepath.Join(customAgents, "use-evil"))
		if runtime.GOOS != "windows" {
			Expect(symSkillErr).NotTo(HaveOccurred())
		}
		if symSkillErr == nil {
			_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-evil"})
			assertDomainErrCode(err, "AQUARIUM_UNSAFE_PATH")
		}

		symRoot := filepath.Join(sandbox, "symlinked-agents-root")
		symRootErr := os.Symlink(customAgents, symRoot)
		if runtime.GOOS != "windows" {
			Expect(symRootErr).NotTo(HaveOccurred())
		}
		if symRootErr == nil {
			envMap["TETHER_AGENTS_SKILLS_ROOT"] = symRoot
			_, err = mgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-mulgae"})
			assertDomainErrCode(err, "AQUARIUM_UNSAFE_PATH")
		}

		symPrimary := filepath.Join(sandbox, "symlinked-aq-root")
		symPrimaryErr := os.Symlink(aqRoot, symPrimary)
		if runtime.GOOS != "windows" {
			Expect(symPrimaryErr).NotTo(HaveOccurred())
		}
		if symPrimaryErr == nil {
			envMap["TETHER_AGENTS_SKILLS_ROOT"] = customAgents
			unsafePrimaryMgr := workspace.NewManager(func() (config.Config, error) {
				cfg := config.Default()
				cfg.AquariumPluginRoot = symPrimary
				return cfg, nil
			}, func(k string) string { return envMap[k] }, func() (string, error) { return mockHome, nil })
			_, err = unsafePrimaryMgr.AquariumLoad(ctx, workspace.AquariumLoadInput{Skill: "use-mulgae"})
			assertDomainErrCode(err, "AQUARIUM_UNSAFE_PATH")
		}
	})
})
