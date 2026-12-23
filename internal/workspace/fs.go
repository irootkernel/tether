package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"tether/internal/mcp"
)

const (
	MaxFSReadBytes = 2 * 1024 * 1024
)

// HandleWorkspaceList implements the `workspace_list` MCP tool (`readOnlyHint: true`).
func (m *Manager) HandleWorkspaceList(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Workspace string `json:"workspace"`
		RelPath   string `json:"rel_path"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
		}
	}

	roots, _, err := m.CanonicalRoots()
	if err != nil {
		return nil, err
	}
	projects, err := m.DiscoverProjects(ctx, roots)
	if err != nil {
		return nil, err
	}
	if projects == nil {
		projects = []ProjectInfo{}
	}

	result := map[string]any{
		"workspace_roots": roots,
		"projects":        projects,
	}

	if strings.TrimSpace(args.Workspace) != "" {
		dirPath, _, resolveErr := m.ResolveExistingTarget(ctx, args.Workspace, args.RelPath)
		if resolveErr != nil {
			return nil, resolveErr
		}
		fi, statErr := os.Stat(dirPath)
		if statErr != nil || !fi.IsDir() {
			return nil, &mcp.ToolError{
				Code:    "FS_NOT_DIRECTORY",
				Message: fmt.Sprintf("%q is not a directory", dirPath),
			}
		}
		entries, listErr := listDirectoryEntries(dirPath)
		if listErr != nil {
			return nil, listErr
		}
		result["inspected_path"] = dirPath
		result["entries"] = entries
	}
	return result, nil
}

// HandleFSRead implements the `fs_read` MCP tool (`readOnlyHint: true`).
func (m *Manager) HandleFSRead(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Workspace string `json:"workspace"`
		RelPath   string `json:"rel_path"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	if args.StartLine < 0 || args.EndLine < 0 || (args.StartLine > 0 && args.EndLine > 0 && args.EndLine < args.StartLine) {
		return nil, &mcp.ToolError{
			Code:    "INVALID_LINE_RANGE",
			Message: "start_line and end_line must be positive 1-indexed integers with end_line >= start_line",
		}
	}

	targetPath, wsDir, err := m.ResolveExistingTarget(ctx, args.Workspace, args.RelPath)
	if err != nil {
		return nil, err
	}

	fi, err := os.Stat(targetPath)
	if err != nil {
		return nil, err
	}
	rel, _ := filepath.Rel(wsDir, targetPath)

	if fi.IsDir() {
		entries, err := listDirectoryEntries(targetPath)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"kind":      "directory",
			"workspace": wsDir,
			"path":      targetPath,
			"rel_path":  filepath.ToSlash(rel),
			"entries":   entries,
		}, nil
	}
	if !fi.Mode().IsRegular() {
		return nil, &mcp.ToolError{
			Code:    "FS_UNSUPPORTED_TYPE",
			Message: "fs_read supports only regular UTF-8 files and directories",
		}
	}
	if fi.Size() > MaxFSReadBytes {
		return nil, &mcp.ToolError{
			Code:    "FS_FILE_TOO_LARGE",
			Message: fmt.Sprintf("file size %d exceeds %d-byte fs_read limit", fi.Size(), MaxFSReadBytes),
		}
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		return nil, err
	}
	if bytes.IndexByte(data, 0x00) >= 0 || !utf8.Valid(data) {
		return nil, &mcp.ToolError{
			Code:    "FS_NOT_UTF8",
			Message: "fs_read refuses binary or non-UTF-8 file contents",
		}
	}

	text := string(data)
	var lines []string
	if text != "" {
		trimmed := strings.TrimSuffix(text, "\n")
		lines = strings.Split(trimmed, "\n")
	}
	totalLines := len(lines)

	start := 1
	if args.StartLine > 0 {
		start = args.StartLine
	}
	end := totalLines
	if args.EndLine > 0 && args.EndLine < end {
		end = args.EndLine
	}

	var sliced string
	if totalLines == 0 || start > totalLines {
		sliced = ""
		if totalLines == 0 {
			start = 0
			end = 0
		}
	} else {
		sliced = strings.Join(lines[start-1:end], "\n")
		if strings.HasSuffix(text, "\n") && end == totalLines {
			sliced += "\n"
		}
	}

	return map[string]any{
		"kind":        "file",
		"workspace":   wsDir,
		"path":        targetPath,
		"rel_path":    filepath.ToSlash(rel),
		"size_bytes":  len(data),
		"total_lines": totalLines,
		"start_line":  start,
		"end_line":    end,
		"content":     sliced,
	}, nil
}

// HandleFSEdit implements the `fs_edit` MCP tool (`readOnlyHint: false`).
func (m *Manager) HandleFSEdit(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Workspace   string `json:"workspace"`
		RelPath     string `json:"rel_path"`
		Target      string `json:"target"`
		Replacement string `json:"replacement"`
		Create      bool   `json:"create"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, &mcp.ToolError{Code: "INVALID_ARGUMENTS", Message: err.Error()}
	}
	if !utf8.ValidString(args.Replacement) || !utf8.ValidString(args.Target) {
		return nil, &mcp.ToolError{Code: "FS_NOT_UTF8", Message: "target and replacement must be valid UTF-8"}
	}

	targetPath, wsDir, err := m.ResolveEditTarget(ctx, args.Workspace, args.RelPath)
	if err != nil {
		return nil, err
	}
	rel, _ := filepath.Rel(wsDir, targetPath)

	if args.Create {
		if _, err := os.Lstat(targetPath); err == nil {
			return nil, &mcp.ToolError{
				Code:    "FS_ALREADY_EXISTS",
				Message: fmt.Sprintf("file %q already exists; set create=false to edit an existing file", args.RelPath),
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}

		parent := filepath.Dir(targetPath)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return nil, fmt.Errorf("create parent directories: %w", err)
		}
		f, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				return nil, &mcp.ToolError{Code: "FS_ALREADY_EXISTS", Message: "file already exists"}
			}
			return nil, err
		}
		contentBytes := []byte(args.Replacement)
		if _, err := f.Write(contentBytes); err != nil {
			_ = f.Close()
			_ = os.Remove(targetPath)
			return nil, err
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
		return map[string]any{
			"action":     "created",
			"workspace":  wsDir,
			"path":       targetPath,
			"rel_path":   filepath.ToSlash(rel),
			"size_bytes": len(contentBytes),
		}, nil
	}

	if args.Target == "" {
		return nil, &mcp.ToolError{
			Code:    "FS_INVALID_TARGET",
			Message: "target must be non-empty when create is false",
		}
	}

	fi, err := os.Lstat(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &mcp.ToolError{
				Code:    "FS_NOT_FOUND",
				Message: fmt.Sprintf("file %q does not exist", args.RelPath),
			}
		}
		return nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, &mcp.ToolError{
			Code:    "WORKSPACE_OUTSIDE_ROOTS",
			Message: fmt.Sprintf("refusing to edit non-regular or symlinked file %q", args.RelPath),
		}
	}

	origBytes, err := os.ReadFile(targetPath)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(origBytes) {
		return nil, &mcp.ToolError{Code: "FS_NOT_UTF8", Message: "cannot apply text block edit to non-UTF-8 file"}
	}
	origText := string(origBytes)

	matches := strings.Count(origText, args.Target)
	if matches == 0 {
		return nil, &mcp.ToolError{
			Code:    "FS_TARGET_NOT_FOUND",
			Message: fmt.Sprintf("target block was not found in %q", args.RelPath),
		}
	}
	if matches > 1 {
		return nil, &mcp.ToolError{
			Code:    "FS_TARGET_AMBIGUOUS",
			Message: fmt.Sprintf("target block matched %d locations in %q; supply a larger unique block", matches, args.RelPath),
		}
	}

	updated := strings.Replace(origText, args.Target, args.Replacement, 1)
	if err := writeFileAtomicPerm(targetPath, []byte(updated), fi.Mode().Perm()); err != nil {
		return nil, err
	}

	return map[string]any{
		"action":     "edited",
		"workspace":  wsDir,
		"path":       targetPath,
		"rel_path":   filepath.ToSlash(rel),
		"size_bytes": len(updated),
	}, nil
}

func writeFileAtomicPerm(targetPath string, content []byte, perm os.FileMode) error {
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".tether-edit-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func listDirectoryEntries(dir string) ([]DirEntryInfo, error) {
	raw, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]DirEntryInfo, 0, len(raw))
	for _, de := range raw {
		fi, lerr := os.Lstat(filepath.Join(dir, de.Name()))
		if lerr != nil {
			continue
		}
		kind := "file"
		var size int64
		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			kind = "symlink"
		case fi.IsDir():
			kind = "directory"
		default:
			size = fi.Size()
		}
		entries = append(entries, DirEntryInfo{
			Name:      de.Name(),
			Type:      kind,
			SizeBytes: size,
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}
