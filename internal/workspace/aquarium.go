package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"tether/internal/mcp"
)

var skillSlugRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// HandleAquariumLoad implements the `aquarium_load` MCP tool (`readOnlyHint: true`).
func (m *Manager) HandleAquariumLoad(_ context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Skill   string `json:"skill"`
		RefPath string `json:"ref_path"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}

	skill := strings.TrimSpace(args.Skill)
	if !skillSlugRe.MatchString(skill) {
		return nil, &mcp.ToolError{
			Code:    "AQUARIUM_INVALID_SKILL",
			Message: fmt.Sprintf("skill %q must match ^[a-z][a-z0-9-]{0,63}$", args.Skill),
		}
	}

	pluginRoot, err := m.resolveAquariumPluginRoot()
	if err != nil {
		return nil, err
	}

	skillDir, err := locateSkillDirNoSymlink(pluginRoot, skill)
	if err != nil {
		return nil, err
	}

	ref := strings.TrimSpace(args.RefPath)
	var targetPath string
	if ref == "" {
		p, err := verifyRelativeNoSymlinks(skillDir, "SKILL.md", pluginRoot)
		if err != nil {
			return nil, err
		}
		targetPath = p
	} else {
		normRef := filepath.ToSlash(filepath.Clean(filepath.FromSlash(ref)))
		if !strings.HasPrefix(normRef, "references/") || !strings.HasSuffix(normRef, ".md") || strings.Contains(normRef, "..") {
			return nil, &mcp.ToolError{
				Code:    "AQUARIUM_INVALID_REF_PATH",
				Message: fmt.Sprintf("ref_path %q must be a relative Markdown file under references/*.md", args.RefPath),
			}
		}

		// Check skill-local `references/*.md` first, falling back to shared `<aquarium_plugin_root>/references/*.md`.
		if p, skillErr := verifyRelativeNoSymlinks(skillDir, normRef, pluginRoot); skillErr == nil {
			targetPath = p
		} else if errors.Is(skillErr, os.ErrNotExist) {
			sharedPath, sharedErr := verifyRelativeNoSymlinks(pluginRoot, normRef, pluginRoot)
			if sharedErr != nil {
				if errors.Is(sharedErr, os.ErrNotExist) {
					return nil, &mcp.ToolError{
						Code:    "AQUARIUM_REF_NOT_FOUND",
						Message: fmt.Sprintf("reference %q not found under skill %q or shared Aquarium references", normRef, skill),
					}
				}
				return nil, sharedErr
			}
			targetPath = sharedPath
		} else {
			return nil, skillErr
		}
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &mcp.ToolError{
				Code:    "AQUARIUM_SKILL_NOT_FOUND",
				Message: fmt.Sprintf("Aquarium skill %q SKILL.md does not exist", skill),
			}
		}
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, &mcp.ToolError{Code: "AQUARIUM_NOT_UTF8", Message: "Aquarium skill document is not valid UTF-8"}
	}

	return map[string]any{
		"skill":         skill,
		"ref_path":      ref,
		"resolved_path": targetPath,
		"size_bytes":    len(data),
		"content":       string(data),
	}, nil
}

func (m *Manager) resolveAquariumPluginRoot() (string, error) {
	var candidate string
	if m.loadConfig != nil {
		cfg, err := m.loadConfig()
		if err != nil {
			return "", &mcp.ToolError{Code: "CONFIG_INVALID", Message: err.Error()}
		}
		candidate = strings.TrimSpace(cfg.AquariumPluginRoot)
	}
	if candidate == "" {
		home, err := m.homeDir()
		if err != nil || home == "" {
			return "", &mcp.ToolError{
				Code:    "AQUARIUM_NOT_FOUND",
				Message: "aquarium_plugin_root is not configured and user home could not be resolved",
			}
		}
		candidate = filepath.Join(home, ".gemini", "config", "plugins", "aquarium")
	}

	fi, err := os.Lstat(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", &mcp.ToolError{
				Code:    "AQUARIUM_NOT_FOUND",
				Message: fmt.Sprintf("Aquarium plugin root %q does not exist", candidate),
			}
		}
		return "", err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", &mcp.ToolError{
			Code:    "AQUARIUM_UNSAFE_PATH",
			Message: fmt.Sprintf("Aquarium plugin root %q must not be a symlink", candidate),
		}
	}
	realRoot, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", &mcp.ToolError{Code: "AQUARIUM_NOT_FOUND", Message: err.Error()}
	}
	rfi, err := os.Stat(realRoot)
	if err != nil || !rfi.IsDir() {
		return "", &mcp.ToolError{
			Code:    "AQUARIUM_NOT_FOUND",
			Message: fmt.Sprintf("Aquarium plugin root %q is not a directory", candidate),
		}
	}
	return filepath.Clean(realRoot), nil
}

func locateSkillDirNoSymlink(realPluginRoot, skill string) (string, error) {
	// Standard layout: <plugin_root>/skills/<skill>
	skillsSub := filepath.Join(realPluginRoot, "skills")
	if fi, err := os.Lstat(skillsSub); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", &mcp.ToolError{Code: "AQUARIUM_UNSAFE_PATH", Message: "skills directory must not be a symlink"}
		}
		if fi.IsDir() {
			cand := filepath.Join(skillsSub, skill)
			cfi, cerr := os.Lstat(cand)
			if cerr == nil {
				if cfi.Mode()&os.ModeSymlink != 0 {
					return "", &mcp.ToolError{Code: "AQUARIUM_UNSAFE_PATH", Message: fmt.Sprintf("skill directory %q must not be a symlink", skill)}
				}
				if cfi.IsDir() {
					return cand, nil
				}
			}
		}
	}

	// Direct layout fallback: <plugin_root>/<skill>
	direct := filepath.Join(realPluginRoot, skill)
	dfi, derr := os.Lstat(direct)
	if derr == nil {
		if dfi.Mode()&os.ModeSymlink != 0 {
			return "", &mcp.ToolError{Code: "AQUARIUM_UNSAFE_PATH", Message: fmt.Sprintf("skill directory %q must not be a symlink", skill)}
		}
		if dfi.IsDir() {
			return direct, nil
		}
	}

	return "", &mcp.ToolError{
		Code:    "AQUARIUM_SKILL_NOT_FOUND",
		Message: fmt.Sprintf("Aquarium skill %q was not found under %q", skill, realPluginRoot),
	}
}

func verifyRelativeNoSymlinks(baseDir, relSlash, realPluginRoot string) (string, error) {
	cur := baseDir
	parts := strings.Split(relSlash, "/")
	for idx, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", &mcp.ToolError{Code: "AQUARIUM_UNSAFE_PATH", Message: "invalid path segment"}
		}
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if err != nil {
			return "", err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", &mcp.ToolError{
				Code:    "AQUARIUM_UNSAFE_PATH",
				Message: fmt.Sprintf("symlink %q is prohibited inside Aquarium skill tree", relSlash),
			}
		}
		if idx < len(parts)-1 && !fi.IsDir() {
			return "", os.ErrNotExist
		}
		if idx == len(parts)-1 && !fi.Mode().IsRegular() {
			return "", &mcp.ToolError{
				Code:    "AQUARIUM_UNSAFE_PATH",
				Message: fmt.Sprintf("target %q must be a regular Markdown file", relSlash),
			}
		}
	}

	realTarget, err := filepath.EvalSymlinks(cur)
	if err != nil || !IsWithinRoots(realTarget, []string{realPluginRoot}) {
		return "", &mcp.ToolError{
			Code:    "AQUARIUM_UNSAFE_PATH",
			Message: fmt.Sprintf("target %q escapes Aquarium plugin root", relSlash),
		}
	}
	return realTarget, nil
}
