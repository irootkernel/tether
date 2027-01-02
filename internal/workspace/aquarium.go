package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"tether/internal/config"
	"tether/internal/domain"
)

var skillSlugRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

var allowlistedPairedToolSkills = map[string]struct{}{
	"supervise-channel":       {},
	"report-channel":          {},
	"start-exchange":          {},
	"join-exchange":           {},
	"lore-commits":            {},
	"lore-query":              {},
	"create-podway-procedure": {},
	"stack-diagram":           {},
}

func isAllowlistedPairedToolSkill(skill string) bool {
	if strings.HasPrefix(skill, "use-") && len(skill) > len("use-") {
		return true
	}
	_, ok := allowlistedPairedToolSkills[skill]
	return ok
}

func isAquariumMissingErr(err error) bool {
	de, ok := domain.AsError(err)
	if !ok {
		return false
	}
	return de.Code == "AQUARIUM_NOT_FOUND" || de.Code == "AQUARIUM_SKILL_NOT_FOUND"
}

// AquariumLoadInput describes typed domain parameters for loading a live host Aquarium skill or reference file.
type AquariumLoadInput struct {
	Skill   string `json:"skill"`
	RefPath string `json:"ref_path"`
}

// AquariumLoadResult returns UTF-8 Markdown content from aquarium_plugin_root.
type AquariumLoadResult struct {
	Skill         string   `json:"skill"`
	RefPath       string   `json:"ref_path"`
	ResolvedPath  string   `json:"resolved_path"`
	SizeBytes     int      `json:"size_bytes"`
	Content       string   `json:"content"`
	AvailableRefs []string `json:"available_refs,omitempty"`
}

func normalizeAquariumSkillSlug(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "$")
	s = strings.TrimPrefix(s, "aquarium:")
	return s
}

// AquariumLoad reads a live host Aquarium SKILL.md or references/*.md file safely without following symlinks,
// falling back to allowlisted paired tool skills under <userHome>/.agents/skills/ when absent from aquarium_plugin_root.
func (m *Manager) AquariumLoad(_ context.Context, in AquariumLoadInput) (AquariumLoadResult, error) {
	skill := normalizeAquariumSkillSlug(in.Skill)
	if !skillSlugRe.MatchString(skill) {
		return AquariumLoadResult{}, domain.NewError("AQUARIUM_INVALID_SKILL", fmt.Sprintf("skill %q must match ^[a-z][a-z0-9-]{0,63}$ (optional leading $ or aquarium: prefix)", in.Skill))
	}

	rawRef := strings.TrimSpace(in.RefPath)
	normRef := ""
	if rawRef != "" && rawRef != "SKILL.md" {
		cleaned := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rawRef)))
		if !strings.HasPrefix(cleaned, "references/") || !strings.HasSuffix(cleaned, ".md") || strings.Contains(cleaned, "..") {
			return AquariumLoadResult{}, domain.NewError("AQUARIUM_INVALID_REF_PATH", fmt.Sprintf("ref_path %q must be SKILL.md or a relative Markdown file under references/*.md", in.RefPath))
		}
		normRef = cleaned
	}

	// Step A: Primary <aquarium_plugin_root> lookup.
	var primaryErr error
	pluginRoot, err := m.resolveAquariumPluginRoot()
	if err != nil {
		primaryErr = err
	} else {
		skillDir, locErr := locateSkillDirNoSymlink(pluginRoot, skill)
		if locErr != nil {
			primaryErr = locErr
		} else {
			return loadSkillDocument(skill, normRef, skillDir, pluginRoot, true)
		}
	}

	// Step B: Closed allowlisted <agents_skills_root> fallback on AQUARIUM_NOT_FOUND / AQUARIUM_SKILL_NOT_FOUND only.
	if isAquariumMissingErr(primaryErr) && isAllowlistedPairedToolSkill(skill) {
		explicitAgentsRoot := ""
		ignoreLocal := false
		if m.getenv != nil {
			explicitAgentsRoot = strings.TrimSpace(m.getenv("TETHER_AGENTS_SKILLS_ROOT"))
			ignoreLocal = strings.TrimSpace(m.getenv("TETHER_IGNORE_LOCAL_CONFIG")) == "1"
		}
		if explicitAgentsRoot != "" || !ignoreLocal {
			agentsSkillDir, fbErr := m.locateAgentsPairedSkillDirNoSymlink(explicitAgentsRoot, skill)
			if fbErr == nil {
				return loadSkillDocument(skill, normRef, agentsSkillDir, agentsSkillDir, false)
			}
			if !isAquariumMissingErr(fbErr) {
				return AquariumLoadResult{}, fbErr
			}
		}
	}

	return AquariumLoadResult{}, primaryErr
}

func loadSkillDocument(skill, normRef, skillDir, containmentRoot string, allowSharedFallback bool) (AquariumLoadResult, error) {
	var targetPath string
	var canonicalRef string
	var availableRefs []string
	if normRef == "" {
		p, err := verifyRelativeNoSymlinks(skillDir, "SKILL.md", containmentRoot)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return AquariumLoadResult{}, domain.NewError("AQUARIUM_SKILL_NOT_FOUND", fmt.Sprintf("Aquarium skill %q SKILL.md does not exist", skill))
			}
			return AquariumLoadResult{}, err
		}
		targetPath = p
		canonicalRef = ""
		availableRefs = listMarkdownRefsNoSymlinks(skillDir, containmentRoot)
	} else {
		canonicalRef = normRef
		if p, skillErr := verifyRelativeNoSymlinks(skillDir, normRef, containmentRoot); skillErr == nil {
			targetPath = p
		} else if errors.Is(skillErr, os.ErrNotExist) {
			if allowSharedFallback {
				sharedPath, sharedErr := verifyRelativeNoSymlinks(containmentRoot, normRef, containmentRoot)
				if sharedErr == nil {
					targetPath = sharedPath
				} else if !errors.Is(sharedErr, os.ErrNotExist) {
					return AquariumLoadResult{}, sharedErr
				}
			}
			if targetPath == "" {
				var sharedRefs []string
				if allowSharedFallback {
					sharedRefs = listMarkdownRefsNoSymlinks(containmentRoot, containmentRoot)
				}
				return AquariumLoadResult{}, domain.NewErrorWithDetails(
					"AQUARIUM_REF_NOT_FOUND",
					fmt.Sprintf("reference %q not found under skill %q or shared Aquarium references", normRef, skill),
					map[string]any{
						"available_skill_refs":  nonNilStrings(listMarkdownRefsNoSymlinks(skillDir, containmentRoot)),
						"available_shared_refs": nonNilStrings(sharedRefs),
					},
				)
			}
		} else {
			return AquariumLoadResult{}, skillErr
		}
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return AquariumLoadResult{}, domain.NewError("AQUARIUM_SKILL_NOT_FOUND", fmt.Sprintf("Aquarium skill %q SKILL.md does not exist", skill))
		}
		return AquariumLoadResult{}, err
	}
	if !utf8.Valid(data) {
		return AquariumLoadResult{}, domain.NewError("AQUARIUM_NOT_UTF8", "Aquarium skill document is not valid UTF-8")
	}

	return AquariumLoadResult{
		Skill:         skill,
		RefPath:       canonicalRef,
		ResolvedPath:  targetPath,
		SizeBytes:     len(data),
		Content:       string(data),
		AvailableRefs: availableRefs,
	}, nil
}

func (m *Manager) locateAgentsPairedSkillDirNoSymlink(explicitRoot, skill string) (string, error) {
	candidate := explicitRoot
	if candidate == "" {
		home, err := m.homeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", domain.NewError("AQUARIUM_NOT_FOUND", "agents skills root could not be resolved")
		}
		candidate = filepath.Join(home, ".agents", "skills")
	}

	isLink, err := config.IsReparseOrSymlink(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", domain.NewError("AQUARIUM_NOT_FOUND", fmt.Sprintf("agents skills root %q does not exist", candidate))
		}
		return "", err
	}
	if isLink {
		return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("agents skills root %q must not be a symlink or reparse point", candidate))
	}
	realAgentsRoot, err := config.ResolveRealPath(candidate)
	if err != nil {
		return "", domain.NewError("AQUARIUM_NOT_FOUND", err.Error())
	}
	rfi, err := os.Stat(realAgentsRoot)
	if err != nil || !rfi.IsDir() {
		return "", domain.NewError("AQUARIUM_NOT_FOUND", fmt.Sprintf("agents skills root %q is not a directory", candidate))
	}

	skillCand := filepath.Join(realAgentsRoot, skill)
	sLink, err := config.IsReparseOrSymlink(skillCand)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", domain.NewError("AQUARIUM_SKILL_NOT_FOUND", fmt.Sprintf("paired tool skill %q was not found under %q", skill, realAgentsRoot))
		}
		return "", err
	}
	if sLink {
		return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("paired tool skill directory %q must not be a symlink or reparse point", skill))
	}
	sfi, err := os.Lstat(skillCand)
	if err != nil || !sfi.IsDir() {
		return "", domain.NewError("AQUARIUM_SKILL_NOT_FOUND", fmt.Sprintf("paired tool skill %q is not a directory", skill))
	}
	realSkillDir, err := config.ResolveRealPath(skillCand)
	if err != nil || !IsWithinRoots(realSkillDir, []string{realAgentsRoot}) {
		return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("paired tool skill %q escapes agents skills root", skill))
	}
	return realSkillDir, nil
}

func listMarkdownRefsNoSymlinks(baseDir, realPluginRoot string) []string {
	refsRoot := filepath.Join(baseDir, "references")
	isLink, err := config.IsReparseOrSymlink(refsRoot)
	if err != nil || isLink {
		return nil
	}
	fi, err := os.Lstat(refsRoot)
	if err != nil || !fi.IsDir() {
		return nil
	}

	var out []string
	var walk func(curDir, relPrefix string)
	walk = func(curDir, relPrefix string) {
		entries, err := os.ReadDir(curDir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == "" || strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(curDir, name)
			eLink, lerr := config.IsReparseOrSymlink(full)
			if lerr != nil || eLink {
				continue
			}
			efi, lerr := os.Lstat(full)
			if lerr != nil {
				continue
			}
			relSlash := relPrefix + "/" + name
			if efi.IsDir() {
				walk(full, relSlash)
				continue
			}
			if efi.Mode().IsRegular() && strings.HasSuffix(name, ".md") {
				if _, verr := verifyRelativeNoSymlinks(baseDir, relSlash, realPluginRoot); verr == nil {
					out = append(out, relSlash)
				}
			}
		}
	}
	walk(refsRoot, "references")
	sort.Strings(out)
	return out
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func (m *Manager) resolveAquariumPluginRoot() (string, error) {
	var candidate string
	if m.loadConfig != nil {
		cfg, err := m.loadConfig()
		if err != nil {
			return "", domain.NewError("CONFIG_INVALID", err.Error())
		}
		candidate = strings.TrimSpace(cfg.AquariumPluginRoot)
	}
	if candidate == "" {
		home, err := m.homeDir()
		if err != nil || home == "" {
			return "", domain.NewError("AQUARIUM_NOT_FOUND", "aquarium_plugin_root is not configured and user home could not be resolved")
		}
		candidate = filepath.Join(home, ".gemini", "config", "plugins", "aquarium")
	}

	isLink, err := config.IsReparseOrSymlink(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", domain.NewError("AQUARIUM_NOT_FOUND", fmt.Sprintf("Aquarium plugin root %q does not exist", candidate))
		}
		return "", err
	}
	if isLink {
		return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("Aquarium plugin root %q must not be a symlink", candidate))
	}
	realRoot, err := config.ResolveRealPath(candidate)
	if err != nil {
		return "", domain.NewError("AQUARIUM_NOT_FOUND", err.Error())
	}
	rfi, err := os.Stat(realRoot)
	if err != nil || !rfi.IsDir() {
		return "", domain.NewError("AQUARIUM_NOT_FOUND", fmt.Sprintf("Aquarium plugin root %q is not a directory", candidate))
	}
	return realRoot, nil
}

func locateSkillDirNoSymlink(realPluginRoot, skill string) (string, error) {
	skillsSub := filepath.Join(realPluginRoot, "skills")
	if isLink, err := config.IsReparseOrSymlink(skillsSub); err == nil {
		if isLink {
			return "", domain.NewError("AQUARIUM_UNSAFE_PATH", "skills directory must not be a symlink")
		}
		if fi, statErr := os.Lstat(skillsSub); statErr == nil && fi.IsDir() {
			cand := filepath.Join(skillsSub, skill)
			if cLink, cerr := config.IsReparseOrSymlink(cand); cerr == nil {
				if cLink {
					return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("skill directory %q must not be a symlink", skill))
				}
				if cfi, cStatErr := os.Lstat(cand); cStatErr == nil && cfi.IsDir() {
					return cand, nil
				}
			}
		}
	}

	direct := filepath.Join(realPluginRoot, skill)
	if dLink, derr := config.IsReparseOrSymlink(direct); derr == nil {
		if dLink {
			return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("skill directory %q must not be a symlink", skill))
		}
		if dfi, dStatErr := os.Lstat(direct); dStatErr == nil && dfi.IsDir() {
			return direct, nil
		}
	}

	return "", domain.NewError("AQUARIUM_SKILL_NOT_FOUND", fmt.Sprintf("Aquarium skill %q was not found under %q", skill, realPluginRoot))
}

func verifyRelativeNoSymlinks(baseDir, relSlash, realPluginRoot string) (string, error) {
	cur := baseDir
	parts := strings.Split(relSlash, "/")
	for idx, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", domain.NewError("AQUARIUM_UNSAFE_PATH", "invalid path segment")
		}
		cur = filepath.Join(cur, seg)
		isLink, err := config.IsReparseOrSymlink(cur)
		if err != nil {
			return "", err
		}
		if isLink {
			return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("symlink %q is prohibited inside Aquarium skill tree", relSlash))
		}
		fi, err := os.Lstat(cur)
		if err != nil {
			return "", err
		}
		if idx < len(parts)-1 && !fi.IsDir() {
			return "", os.ErrNotExist
		}
		if idx == len(parts)-1 && !fi.Mode().IsRegular() {
			return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("target %q must be a regular Markdown file", relSlash))
		}
	}

	realTarget, err := config.ResolveRealPath(cur)
	if err != nil || !IsWithinRoots(realTarget, []string{realPluginRoot}) {
		return "", domain.NewError("AQUARIUM_UNSAFE_PATH", fmt.Sprintf("target %q escapes Aquarium plugin root", relSlash))
	}
	return realTarget, nil
}
