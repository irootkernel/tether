package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tether/internal/config"
	"tether/internal/mcp"
)

const (
	MaxDiscoveryDepth = 3
)

var skippedDiscoveryDirs = map[string]struct{}{
	".git":         {},
	"node_modules": {},
	".venv":        {},
	"vendor":       {},
	"dist":         {},
	"bin":          {},
	"target":       {},
	".podway":      {},
	".gaori":       {},
	".mulgae":      {},
	".sorage":      {},
	".ruff_cache":  {},
}

// ProjectInfo describes a Git repository discovered beneath configured workspace_roots.
type ProjectInfo struct {
	Slug      string `json:"slug"`
	RelPath   string `json:"rel_path"`
	Path      string `json:"path"`
	Root      string `json:"root"`
	Branch    string `json:"branch"`
	Dirty     bool   `json:"dirty"`
	Ambiguous bool   `json:"ambiguous,omitempty"`
}

// DirEntryInfo describes a single entry returned by workspace_list or fs_read on a directory.
type DirEntryInfo struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// DirtyProbeFunc optionally checks whether a Git worktree has uncommitted modifications.
type DirtyProbeFunc func(ctx context.Context, repoPath string) bool

// Manager enforces 2-tier workspace_roots realpath containment, alias resolution, file operations, term_exec, and aquarium_load.
type Manager struct {
	loadConfig func() (config.Config, error)
	getenv     func(string) string
	homeDir    func() (string, error)
	dirtyProbe DirtyProbeFunc
	cmdRunner  CommandRunner
}

// NewManager creates a workspace Manager backed by live config loading.
func NewManager(loadConfig func() (config.Config, error), getenv func(string) string, homeDir func() (string, error)) *Manager {
	if getenv == nil {
		getenv = os.Getenv
	}
	if homeDir == nil {
		homeDir = os.UserHomeDir
	}
	return &Manager{
		loadConfig: loadConfig,
		getenv:     getenv,
		homeDir:    homeDir,
		dirtyProbe: defaultGitDirtyProbe,
	}
}

// SetDirtyProbe overrides the Git worktree dirty probe (used by pure in-memory unit tests to avoid spawning git subprocesses).
func (m *Manager) SetDirtyProbe(fn DirtyProbeFunc) {
	m.dirtyProbe = fn
}

func defaultGitDirtyProbe(ctx context.Context, repoPath string) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, "git", "-C", repoPath, "status", "--porcelain", "--untracked-files=normal")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return len(strings.TrimSpace(string(out))) > 0
}

// CanonicalRoots loads and realpath-resolves all configured workspace_roots, failing closed if empty.
func (m *Manager) CanonicalRoots() ([]string, config.Config, error) {
	if m.loadConfig == nil {
		return nil, config.Config{}, &mcp.ToolError{
			Code:    "WORKSPACE_NOT_CONFIGURED",
			Message: "workspace configuration loader is unavailable",
		}
	}
	cfg, err := m.loadConfig()
	if err != nil {
		return nil, config.Config{}, &mcp.ToolError{
			Code:    "CONFIG_INVALID",
			Message: err.Error(),
		}
	}
	rawRoots, err := cfg.SplitWorkspaceRoots()
	if err != nil {
		return nil, cfg, &mcp.ToolError{
			Code:    "CONFIG_INVALID",
			Message: err.Error(),
		}
	}
	if len(rawRoots) == 0 {
		return nil, cfg, &mcp.ToolError{
			Code:    "WORKSPACE_NOT_CONFIGURED",
			Message: "workspace_roots is empty in config.yaml; configure at least one canonical directory first",
		}
	}

	seen := make(map[string]struct{}, len(rawRoots))
	roots := make([]string, 0, len(rawRoots))
	for _, r := range rawRoots {
		real, evalErr := filepath.EvalSymlinks(r)
		if evalErr != nil {
			return nil, cfg, &mcp.ToolError{
				Code:    "WORKSPACE_ROOT_INVALID",
				Message: fmt.Sprintf("cannot resolve workspace_root %q: %v", r, evalErr),
			}
		}
		fi, statErr := os.Stat(real)
		if statErr != nil || !fi.IsDir() {
			return nil, cfg, &mcp.ToolError{
				Code:    "WORKSPACE_ROOT_INVALID",
				Message: fmt.Sprintf("workspace_root %q is not an accessible directory", r),
			}
		}
		real = filepath.Clean(real)
		if _, dup := seen[real]; !dup {
			seen[real] = struct{}{}
			roots = append(roots, real)
		}
	}
	return roots, cfg, nil
}

// IsWithinRoots reports whether realTarget lies at or strictly beneath any canonical root.
func IsWithinRoots(realTarget string, canonicalRoots []string) bool {
	realTarget = filepath.Clean(realTarget)
	for _, root := range canonicalRoots {
		root = filepath.Clean(root)
		if realTarget == root {
			return true
		}
		prefix := root + string(filepath.Separator)
		if root == string(filepath.Separator) {
			prefix = string(filepath.Separator)
		}
		if strings.HasPrefix(realTarget, prefix) {
			return true
		}
	}
	return false
}

// DiscoverProjects scans canonicalRoots up to depth 3 without following directory symlinks and indexes Git repositories.
func (m *Manager) DiscoverProjects(ctx context.Context, canonicalRoots []string) ([]ProjectInfo, error) {
	var projects []ProjectInfo
	slugCounts := make(map[string]int)

	for _, root := range canonicalRoots {
		var walk func(dir string, depth int) error
		walk = func(dir string, depth int) error {
			if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
				rel, relErr := filepath.Rel(root, dir)
				if relErr != nil || rel == "." {
					rel = filepath.Base(dir)
				}
				slug := filepath.Base(dir)
				slugCounts[slug]++
				dirty := false
				if m.dirtyProbe != nil {
					dirty = m.dirtyProbe(ctx, dir)
				}
				projects = append(projects, ProjectInfo{
					Slug:    slug,
					RelPath: filepath.ToSlash(rel),
					Path:    dir,
					Root:    root,
					Branch:  readGitHeadBranch(dir),
					Dirty:   dirty,
				})
			}
			if depth >= MaxDiscoveryDepth {
				return nil
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil
			}
			for _, entry := range entries {
				name := entry.Name()
				if _, skip := skippedDiscoveryDirs[name]; skip || strings.HasPrefix(name, ".") {
					continue
				}
				child := filepath.Join(dir, name)
				fi, lerr := os.Lstat(child)
				if lerr != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
					continue
				}
				if err := walk(child, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		if err := walk(root, 0); err != nil {
			return nil, err
		}
	}

	sort.Slice(projects, func(i, j int) bool {
		if projects[i].Slug != projects[j].Slug {
			return projects[i].Slug < projects[j].Slug
		}
		return projects[i].Path < projects[j].Path
	})
	for i := range projects {
		if slugCounts[projects[i].Slug] > 1 {
			projects[i].Ambiguous = true
		}
	}
	return projects, nil
}

func readGitHeadBranch(repoDir string) string {
	gitPath := filepath.Join(repoDir, ".git")
	fi, err := os.Lstat(gitPath)
	if err != nil {
		return "unknown"
	}
	gitDir := gitPath
	if fi.Mode().IsRegular() {
		raw, rerr := os.ReadFile(gitPath)
		if rerr != nil {
			return "unknown"
		}
		line := strings.TrimSpace(string(raw))
		if after, ok := strings.CutPrefix(line, "gitdir:"); ok {
			cand := strings.TrimSpace(after)
			if !filepath.IsAbs(cand) {
				cand = filepath.Join(repoDir, cand)
			}
			gitDir = filepath.Clean(cand)
		}
	}
	headBytes, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "unknown"
	}
	head := strings.TrimSpace(string(headBytes))
	if ref, ok := strings.CutPrefix(head, "ref:"); ok {
		ref = strings.TrimSpace(ref)
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			return branch
		}
		return ref
	}
	if len(head) > 12 {
		return head[:12]
	}
	if head == "" {
		return "unknown"
	}
	return head
}

// ResolveWorkspace resolves a short project alias, root-relative directory, or canonical path inside workspace_roots.
func (m *Manager) ResolveWorkspace(ctx context.Context, selector string) (string, []string, config.Config, error) {
	roots, cfg, err := m.CanonicalRoots()
	if err != nil {
		return "", nil, cfg, err
	}
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return "", roots, cfg, &mcp.ToolError{
			Code:    "WORKSPACE_REQUIRED",
			Message: "workspace parameter must not be empty",
		}
	}

	// Tier 1: Direct absolute path check.
	if filepath.IsAbs(sel) {
		real, evalErr := filepath.EvalSymlinks(sel)
		if evalErr != nil {
			if errors.Is(evalErr, os.ErrNotExist) {
				return "", roots, cfg, &mcp.ToolError{
					Code:    "WORKSPACE_NOT_FOUND",
					Message: fmt.Sprintf("workspace path %q does not exist", sel),
				}
			}
			return "", roots, cfg, &mcp.ToolError{
				Code:    "WORKSPACE_OUTSIDE_ROOTS",
				Message: fmt.Sprintf("cannot resolve workspace %q: %v", sel, evalErr),
			}
		}
		if !IsWithinRoots(real, roots) {
			return "", roots, cfg, &mcp.ToolError{
				Code:    "WORKSPACE_OUTSIDE_ROOTS",
				Message: fmt.Sprintf("workspace %q resolves outside configured workspace_roots", sel),
			}
		}
		fi, statErr := os.Stat(real)
		if statErr != nil || !fi.IsDir() {
			return "", roots, cfg, &mcp.ToolError{
				Code:    "WORKSPACE_NOT_DIRECTORY",
				Message: fmt.Sprintf("workspace %q is not a directory", sel),
			}
		}
		return real, roots, cfg, nil
	}

	// Reject relative traversal selectors starting with or containing `..` segments that escape roots.
	cleanedRel := filepath.Clean(filepath.FromSlash(sel))
	if cleanedRel == ".." || strings.HasPrefix(cleanedRel, ".."+string(filepath.Separator)) {
		return "", roots, cfg, &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: fmt.Sprintf("relative traversal %q outside workspace_roots is forbidden", sel),
		}
	}

	// Tier 2a: Short Git repository alias discovery match (when selector has no path separator).
	projects, err := m.DiscoverProjects(ctx, roots)
	if err != nil {
		return "", roots, cfg, err
	}
	if !strings.Contains(sel, "/") && !strings.Contains(sel, "\\") && sel != "." {
		var aliasMatches []ProjectInfo
		for _, p := range projects {
			if p.Slug == sel {
				aliasMatches = append(aliasMatches, p)
			}
		}
		if len(aliasMatches) > 1 {
			rels := make([]string, 0, len(aliasMatches))
			for _, m := range aliasMatches {
				rels = append(rels, m.RelPath)
			}
			return "", roots, cfg, &mcp.ToolError{
				Code:    "WORKSPACE_ALIAS_AMBIGUOUS",
				Message: fmt.Sprintf("workspace alias %q is ambiguous across %s; specify the root-relative path", sel, strings.Join(rels, ", ")),
				Details: map[string]any{"candidates": rels},
			}
		}
		if len(aliasMatches) == 1 {
			return aliasMatches[0].Path, roots, cfg, nil
		}
	}

	// Tier 2b: Root-relative directory path across configured workspace_roots.
	var dirMatches []string
	for _, root := range roots {
		cand := filepath.Join(root, cleanedRel)
		real, evalErr := filepath.EvalSymlinks(cand)
		if evalErr != nil {
			continue
		}
		if !IsWithinRoots(real, roots) {
			return "", roots, cfg, &mcp.ToolError{
				Code:    "WORKSPACE_OUTSIDE_ROOTS",
				Message: fmt.Sprintf("workspace %q escapes configured workspace_roots via symlink", sel),
			}
		}
		if fi, statErr := os.Stat(real); statErr == nil && fi.IsDir() {
			dirMatches = append(dirMatches, real)
		}
	}
	if len(dirMatches) > 1 {
		return "", roots, cfg, &mcp.ToolError{
			Code:    "WORKSPACE_ALIAS_AMBIGUOUS",
			Message: fmt.Sprintf("relative workspace %q matched multiple workspace_roots: %s", sel, strings.Join(dirMatches, ", ")),
		}
	}
	if len(dirMatches) == 1 {
		return dirMatches[0], roots, cfg, nil
	}

	return "", roots, cfg, &mcp.ToolError{
		Code:    "WORKSPACE_NOT_FOUND",
		Message: fmt.Sprintf("workspace %q did not match any discovered Git alias or directory inside workspace_roots", sel),
	}
}

// ResolveExistingTarget resolves an existing file or directory inside a workspace while blocking `..` and symlink escapes.
func (m *Manager) ResolveExistingTarget(ctx context.Context, workspaceSel, relPath string) (string, string, error) {
	wsDir, roots, _, err := m.ResolveWorkspace(ctx, workspaceSel)
	if err != nil {
		return "", "", err
	}
	rel := strings.TrimSpace(relPath)
	if rel == "" || rel == "." {
		return wsDir, wsDir, nil
	}
	if filepath.IsAbs(rel) {
		return "", "", &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: "rel_path must be relative to the selected workspace",
		}
	}
	joined := filepath.Join(wsDir, filepath.FromSlash(rel))
	if !IsWithinRoots(joined, roots) {
		return "", "", &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: fmt.Sprintf("rel_path %q escapes configured workspace_roots", relPath),
		}
	}
	real, evalErr := filepath.EvalSymlinks(joined)
	if evalErr != nil {
		if errors.Is(evalErr, os.ErrNotExist) {
			return "", "", &mcp.ToolError{
				Code:    "FS_NOT_FOUND",
				Message: fmt.Sprintf("path %q does not exist in workspace", relPath),
			}
		}
		return "", "", &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: fmt.Sprintf("cannot resolve %q: %v", relPath, evalErr),
		}
	}
	if !IsWithinRoots(real, roots) {
		return "", "", &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: fmt.Sprintf("path %q escapes configured workspace_roots", relPath),
		}
	}
	return real, wsDir, nil
}

// ResolveEditTarget validates a non-symlink file path inside workspace_roots for atomic edit or creation.
func (m *Manager) ResolveEditTarget(ctx context.Context, workspaceSel, relPath string) (string, string, error) {
	wsDir, roots, _, err := m.ResolveWorkspace(ctx, workspaceSel)
	if err != nil {
		return "", "", err
	}
	rel := strings.TrimSpace(relPath)
	if rel == "" || rel == "." || filepath.IsAbs(rel) {
		return "", "", &mcp.ToolError{
			Code:    "FS_INVALID_PATH",
			Message: "rel_path must name a relative file inside the workspace",
		}
	}
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", "", &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: fmt.Sprintf("rel_path %q escapes workspace boundary", relPath),
		}
	}

	target := filepath.Join(wsDir, cleanRel)
	if !IsWithinRoots(target, roots) {
		return "", "", &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: fmt.Sprintf("rel_path %q escapes workspace_roots", relPath),
		}
	}

	// Verify every existing segment beneath wsDir via Lstat is NOT a symlink, and realpath-check deepest existing ancestor.
	cur := wsDir
	for _, seg := range strings.Split(cleanRel, string(filepath.Separator)) {
		cur = filepath.Join(cur, seg)
		fi, lerr := os.Lstat(cur)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) {
				break
			}
			return "", "", lerr
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", "", &mcp.ToolError{
				Code:    "WORKSPACE_OUTSIDE_ROOTS",
				Message: fmt.Sprintf("refusing symlinked path segment %q in fs_edit", relPath),
			}
		}
	}

	ancestor := filepath.Dir(target)
	for {
		if _, statErr := os.Lstat(ancestor); statErr == nil {
			break
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			break
		}
		ancestor = parent
	}
	realAnc, evalErr := filepath.EvalSymlinks(ancestor)
	if evalErr != nil || !IsWithinRoots(realAnc, roots) {
		return "", "", &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: fmt.Sprintf("ancestor of %q resolves outside workspace_roots", relPath),
		}
	}

	return target, wsDir, nil
}
