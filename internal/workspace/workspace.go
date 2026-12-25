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
	"sync"
	"time"

	"tether/internal/config"
	"tether/internal/domain"
)

const (
	MaxDiscoveryDepth    = 3
	DefaultAliasCacheTTL = 2 * time.Second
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

// ProjectLocation holds lightweight structural repository coordinates without running git status subprocesses.
type ProjectLocation struct {
	Slug      string
	RelPath   string
	Path      string
	Root      string
	Ambiguous bool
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

type aliasCacheSnapshot struct {
	rootsKey  string
	expiresAt time.Time
	locations []ProjectLocation
}

// Manager enforces 2-tier workspace_roots realpath containment, alias resolution, file operations, term_exec, and aquarium_load.
type Manager struct {
	loadConfig    func() (config.Config, error)
	getenv        func(string) string
	homeDir       func() (string, error)
	clock         func() time.Time
	dirtyProbe    DirtyProbeFunc
	cmdRunner     CommandRunner
	aliasCacheTTL time.Duration

	cacheMu    sync.Mutex
	aliasCache *aliasCacheSnapshot
}

// NewManager creates a transport-independent workspace domain service.
func NewManager(loadConfig func() (config.Config, error), getenv func(string) string, homeDir func() (string, error)) *Manager {
	if getenv == nil {
		getenv = os.Getenv
	}
	if homeDir == nil {
		homeDir = os.UserHomeDir
	}
	return &Manager{
		loadConfig:    loadConfig,
		getenv:        getenv,
		homeDir:       homeDir,
		clock:         time.Now,
		dirtyProbe:    defaultGitDirtyProbe,
		aliasCacheTTL: DefaultAliasCacheTTL,
	}
}

// SetClock overrides the wall-clock source used for alias cache TTL evaluation.
func (m *Manager) SetClock(clock func() time.Time) {
	if clock != nil {
		m.clock = clock
	}
}

// SetAliasCacheTTL configures how long discovered repository paths are cached in memory (0 disables caching).
func (m *Manager) SetAliasCacheTTL(ttl time.Duration) {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.aliasCacheTTL = ttl
	m.aliasCache = nil
}

// InvalidateAliasCache clears cached repository alias mappings immediately.
func (m *Manager) InvalidateAliasCache() {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.aliasCache = nil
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
		return nil, config.Config{}, domain.NewError("WORKSPACE_NOT_CONFIGURED", "workspace configuration loader is unavailable")
	}
	cfg, err := m.loadConfig()
	if err != nil {
		return nil, config.Config{}, domain.NewError("CONFIG_INVALID", err.Error())
	}
	rawRoots, err := cfg.SplitWorkspaceRoots()
	if err != nil {
		return nil, cfg, domain.NewError("CONFIG_INVALID", err.Error())
	}
	if len(rawRoots) == 0 {
		return nil, cfg, domain.NewError("WORKSPACE_NOT_CONFIGURED", "workspace_roots is empty in config.yaml; configure at least one canonical directory first")
	}

	seen := make(map[string]struct{}, len(rawRoots))
	roots := make([]string, 0, len(rawRoots))
	for _, r := range rawRoots {
		real, evalErr := filepath.EvalSymlinks(r)
		if evalErr != nil {
			return nil, cfg, domain.NewError("WORKSPACE_ROOT_INVALID", fmt.Sprintf("cannot resolve workspace_root %q: %v", r, evalErr))
		}
		fi, statErr := os.Stat(real)
		if statErr != nil || !fi.IsDir() {
			return nil, cfg, domain.NewError("WORKSPACE_ROOT_INVALID", fmt.Sprintf("workspace_root %q is not an accessible directory", r))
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

// DiscoverProjectPaths scans canonicalRoots up to depth 3 without spawning git subprocesses, deduplicating identical canonical repository paths across nested/overlapping roots and serving from TTL cache when warm.
func (m *Manager) DiscoverProjectPaths(canonicalRoots []string) ([]ProjectLocation, error) {
	rootsKey := strings.Join(canonicalRoots, "\x00")
	now := m.clock()

	m.cacheMu.Lock()
	if m.aliasCacheTTL > 0 && m.aliasCache != nil && m.aliasCache.rootsKey == rootsKey && now.Before(m.aliasCache.expiresAt) {
		cached := make([]ProjectLocation, len(m.aliasCache.locations))
		copy(cached, m.aliasCache.locations)
		m.cacheMu.Unlock()
		return cached, nil
	}
	m.cacheMu.Unlock()

	byPath := make(map[string]ProjectLocation)

	for _, root := range canonicalRoots {
		cleanRoot := filepath.Clean(root)
		var walk func(dir string, depth int) error
		walk = func(dir string, depth int) error {
			cleanDir := filepath.Clean(dir)
			if _, err := os.Lstat(filepath.Join(cleanDir, ".git")); err == nil {
				rel, relErr := filepath.Rel(cleanRoot, cleanDir)
				if relErr != nil || rel == "." {
					rel = filepath.Base(cleanDir)
				}
				cand := ProjectLocation{
					Slug:    filepath.Base(cleanDir),
					RelPath: filepath.ToSlash(rel),
					Path:    cleanDir,
					Root:    cleanRoot,
				}
				// When overlapping parent/child roots discover the same repository, prefer the most specific (deepest) root.
				if prev, exists := byPath[cleanDir]; !exists || len(cleanRoot) > len(prev.Root) {
					byPath[cleanDir] = cand
				}
			}
			if depth >= MaxDiscoveryDepth {
				return nil
			}
			entries, err := os.ReadDir(cleanDir)
			if err != nil {
				return nil
			}
			for _, entry := range entries {
				name := entry.Name()
				if _, skip := skippedDiscoveryDirs[name]; skip || strings.HasPrefix(name, ".") {
					continue
				}
				child := filepath.Join(cleanDir, name)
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
		if err := walk(cleanRoot, 0); err != nil {
			return nil, err
		}
	}

	locations := make([]ProjectLocation, 0, len(byPath))
	slugCounts := make(map[string]int, len(byPath))
	for _, loc := range byPath {
		slugCounts[loc.Slug]++
		locations = append(locations, loc)
	}

	sort.Slice(locations, func(i, j int) bool {
		if locations[i].Slug != locations[j].Slug {
			return locations[i].Slug < locations[j].Slug
		}
		return locations[i].Path < locations[j].Path
	})
	for i := range locations {
		if slugCounts[locations[i].Slug] > 1 {
			locations[i].Ambiguous = true
		}
	}

	m.cacheMu.Lock()
	if m.aliasCacheTTL > 0 {
		copied := make([]ProjectLocation, len(locations))
		copy(copied, locations)
		m.aliasCache = &aliasCacheSnapshot{
			rootsKey:  rootsKey,
			expiresAt: now.Add(m.aliasCacheTTL),
			locations: copied,
		}
	}
	m.cacheMu.Unlock()

	return locations, nil
}

// DiscoverProjects enriches discovered repositories with branch and worktree dirty metadata for workspace_list.
func (m *Manager) DiscoverProjects(ctx context.Context, canonicalRoots []string) ([]ProjectInfo, error) {
	locations, err := m.DiscoverProjectPaths(canonicalRoots)
	if err != nil {
		return nil, err
	}
	projects := make([]ProjectInfo, 0, len(locations))
	for _, loc := range locations {
		dirty := false
		if m.dirtyProbe != nil {
			dirty = m.dirtyProbe(ctx, loc.Path)
		}
		projects = append(projects, ProjectInfo{
			Slug:      loc.Slug,
			RelPath:   loc.RelPath,
			Path:      loc.Path,
			Root:      loc.Root,
			Branch:    readGitHeadBranch(loc.Path),
			Dirty:     dirty,
			Ambiguous: loc.Ambiguous,
		})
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

// ResolveWorkspace resolves a short project alias, root-relative directory, or canonical path inside workspace_roots with zero git subprocesses.
func (m *Manager) ResolveWorkspace(_ context.Context, selector string) (string, []string, config.Config, error) {
	roots, cfg, err := m.CanonicalRoots()
	if err != nil {
		return "", nil, cfg, err
	}
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return "", roots, cfg, domain.NewError("WORKSPACE_REQUIRED", "workspace parameter must not be empty")
	}

	// Tier 1: Direct absolute path check.
	if filepath.IsAbs(sel) {
		real, evalErr := filepath.EvalSymlinks(sel)
		if evalErr != nil {
			if errors.Is(evalErr, os.ErrNotExist) {
				return "", roots, cfg, domain.NewError("WORKSPACE_NOT_FOUND", fmt.Sprintf("workspace path %q does not exist", sel))
			}
			return "", roots, cfg, domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("cannot resolve workspace %q: %v", sel, evalErr))
		}
		if !IsWithinRoots(real, roots) {
			return "", roots, cfg, domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("workspace %q resolves outside configured workspace_roots", sel))
		}
		fi, statErr := os.Stat(real)
		if statErr != nil || !fi.IsDir() {
			return "", roots, cfg, domain.NewError("WORKSPACE_NOT_DIRECTORY", fmt.Sprintf("workspace %q is not a directory", sel))
		}
		return real, roots, cfg, nil
	}

	cleanedRel := filepath.Clean(filepath.FromSlash(sel))
	if cleanedRel == ".." || strings.HasPrefix(cleanedRel, ".."+string(filepath.Separator)) {
		return "", roots, cfg, domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("relative traversal %q outside workspace_roots is forbidden", sel))
	}

	// Tier 2a: Fast cached Git repository alias lookup (zero git status subprocesses).
	if !strings.Contains(sel, "/") && !strings.Contains(sel, "\\") && sel != "." {
		locations, err := m.DiscoverProjectPaths(roots)
		if err != nil {
			return "", roots, cfg, err
		}
		var aliasMatches []ProjectLocation
		for _, loc := range locations {
			if loc.Slug == sel {
				aliasMatches = append(aliasMatches, loc)
			}
		}
		if len(aliasMatches) > 1 {
			rels := make([]string, 0, len(aliasMatches))
			for _, match := range aliasMatches {
				rels = append(rels, match.RelPath)
			}
			return "", roots, cfg, domain.NewErrorWithDetails(
				"WORKSPACE_ALIAS_AMBIGUOUS",
				fmt.Sprintf("workspace alias %q is ambiguous across %s; specify the root-relative path", sel, strings.Join(rels, ", ")),
				map[string]any{"candidates": rels},
			)
		}
		if len(aliasMatches) == 1 {
			// Verify cached directory still exists on disk; invalidate cache once on stale miss.
			if fi, statErr := os.Stat(aliasMatches[0].Path); statErr == nil && fi.IsDir() {
				return aliasMatches[0].Path, roots, cfg, nil
			}
			m.InvalidateAliasCache()
		}
	}

	// Tier 2b: Root-relative directory path across configured workspace_roots (deduplicated by canonical realpath).
	var dirMatches []string
	seenRealDirs := make(map[string]struct{})
	for _, root := range roots {
		cand := filepath.Join(root, cleanedRel)
		real, evalErr := filepath.EvalSymlinks(cand)
		if evalErr != nil {
			continue
		}
		real = filepath.Clean(real)
		if !IsWithinRoots(real, roots) {
			return "", roots, cfg, domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("workspace %q escapes configured workspace_roots via symlink", sel))
		}
		if fi, statErr := os.Stat(real); statErr == nil && fi.IsDir() {
			if _, dup := seenRealDirs[real]; !dup {
				seenRealDirs[real] = struct{}{}
				dirMatches = append(dirMatches, real)
			}
		}
	}
	if len(dirMatches) > 1 {
		return "", roots, cfg, domain.NewError("WORKSPACE_ALIAS_AMBIGUOUS", fmt.Sprintf("relative workspace %q matched multiple workspace_roots: %s", sel, strings.Join(dirMatches, ", ")))
	}
	if len(dirMatches) == 1 {
		return dirMatches[0], roots, cfg, nil
	}

	return "", roots, cfg, domain.NewError("WORKSPACE_NOT_FOUND", fmt.Sprintf("workspace %q did not match any discovered Git alias or directory inside workspace_roots", sel))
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
		return "", "", domain.NewError("WORKSPACE_OUTSIDE_ROOTS", "rel_path must be relative to the selected workspace")
	}
	joined := filepath.Join(wsDir, filepath.FromSlash(rel))
	if !IsWithinRoots(joined, roots) {
		return "", "", domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("rel_path %q escapes configured workspace_roots", relPath))
	}
	real, evalErr := filepath.EvalSymlinks(joined)
	if evalErr != nil {
		if errors.Is(evalErr, os.ErrNotExist) {
			return "", "", domain.NewError("FS_NOT_FOUND", fmt.Sprintf("path %q does not exist in workspace", relPath))
		}
		return "", "", domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("cannot resolve %q: %v", relPath, evalErr))
	}
	if !IsWithinRoots(real, roots) {
		return "", "", domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("path %q escapes configured workspace_roots", relPath))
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
		return "", "", domain.NewError("FS_INVALID_PATH", "rel_path must name a relative file inside the workspace")
	}
	cleanRel := filepath.Clean(filepath.FromSlash(rel))
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", "", domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("rel_path %q escapes workspace boundary", relPath))
	}

	target := filepath.Join(wsDir, cleanRel)
	if !IsWithinRoots(target, roots) {
		return "", "", domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("rel_path %q escapes workspace_roots", relPath))
	}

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
			return "", "", domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("refusing symlinked path segment %q in fs_edit", relPath))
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
		return "", "", domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("ancestor of %q resolves outside workspace_roots", relPath))
	}

	return target, wsDir, nil
}
