package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"tether/internal/domain"
)

const (
	MaxFSReadBytes = 2 * 1024 * 1024
)

// ListWorkspacesInput describes typed domain parameters for listing workspaces and optional directory entries.
type ListWorkspacesInput struct {
	Workspace string `json:"workspace"`
	RelPath   string `json:"rel_path"`
}

// ListWorkspacesResult is the typed domain output for workspace discovery.
type ListWorkspacesResult struct {
	WorkspaceRoots []string       `json:"workspace_roots"`
	Projects       []ProjectInfo  `json:"projects"`
	InspectedPath  string         `json:"inspected_path,omitempty"`
	Entries        []DirEntryInfo `json:"entries,omitempty"`
}

// FSReadInput describes typed domain parameters for reading a file or directory.
type FSReadInput struct {
	Workspace string `json:"workspace"`
	RelPath   string `json:"rel_path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

// FSReadResult is the typed domain output for reading a file or directory.
type FSReadResult struct {
	Kind       string         `json:"kind"`
	Workspace  string         `json:"workspace"`
	Path       string         `json:"path"`
	RelPath    string         `json:"rel_path"`
	SizeBytes  int            `json:"size_bytes,omitempty"`
	TotalLines int            `json:"total_lines,omitempty"`
	StartLine  int            `json:"start_line,omitempty"`
	EndLine    int            `json:"end_line,omitempty"`
	Content    string         `json:"content"`
	Entries    []DirEntryInfo `json:"entries,omitempty"`
}

// FSEditInput describes typed domain parameters for creating or atomically editing a regular file.
type FSEditInput struct {
	Workspace   string `json:"workspace"`
	RelPath     string `json:"rel_path"`
	Target      string `json:"target"`
	Replacement string `json:"replacement"`
	Create      bool   `json:"create"`
}

// FSEditResult is the typed domain output for file creation or editing.
type FSEditResult struct {
	Action    string `json:"action"`
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
	RelPath   string `json:"rel_path"`
	SizeBytes int    `json:"size_bytes"`
}

// ListWorkspaces discovers Git projects (including branch/dirty status) and optional directory entries.
func (m *Manager) ListWorkspaces(ctx context.Context, in ListWorkspacesInput) (ListWorkspacesResult, error) {
	roots, _, err := m.CanonicalRoots()
	if err != nil {
		return ListWorkspacesResult{}, err
	}
	projects, err := m.DiscoverProjects(ctx, roots)
	if err != nil {
		return ListWorkspacesResult{}, err
	}
	if projects == nil {
		projects = []ProjectInfo{}
	}

	res := ListWorkspacesResult{
		WorkspaceRoots: roots,
		Projects:       projects,
	}

	if strings.TrimSpace(in.Workspace) != "" {
		dirPath, _, resolveErr := m.ResolveExistingTarget(ctx, in.Workspace, in.RelPath)
		if resolveErr != nil {
			return ListWorkspacesResult{}, resolveErr
		}
		fi, statErr := os.Stat(dirPath)
		if statErr != nil || !fi.IsDir() {
			return ListWorkspacesResult{}, domain.NewError("FS_NOT_DIRECTORY", fmt.Sprintf("%q is not a directory", dirPath))
		}
		entries, listErr := listDirectoryEntries(dirPath)
		if listErr != nil {
			return ListWorkspacesResult{}, listErr
		}
		res.InspectedPath = dirPath
		res.Entries = entries
	}
	return res, nil
}

// FSRead reads UTF-8 file lines or directory entries inside workspace_roots.
func (m *Manager) FSRead(ctx context.Context, in FSReadInput) (FSReadResult, error) {
	if in.StartLine < 0 || in.EndLine < 0 || (in.StartLine > 0 && in.EndLine > 0 && in.EndLine < in.StartLine) {
		return FSReadResult{}, domain.NewError("INVALID_LINE_RANGE", "start_line and end_line must be positive 1-indexed integers with end_line >= start_line")
	}

	targetPath, wsDir, err := m.ResolveExistingTarget(ctx, in.Workspace, in.RelPath)
	if err != nil {
		return FSReadResult{}, err
	}

	fi, err := os.Stat(targetPath)
	if err != nil {
		return FSReadResult{}, err
	}
	rel, _ := filepath.Rel(wsDir, targetPath)

	if fi.IsDir() {
		entries, err := listDirectoryEntries(targetPath)
		if err != nil {
			return FSReadResult{}, err
		}
		return FSReadResult{
			Kind:      "directory",
			Workspace: wsDir,
			Path:      targetPath,
			RelPath:   filepath.ToSlash(rel),
			Entries:   entries,
		}, nil
	}
	if !fi.Mode().IsRegular() {
		return FSReadResult{}, domain.NewError("FS_UNSUPPORTED_TYPE", "fs_read supports only regular UTF-8 files and directories")
	}
	if fi.Size() > MaxFSReadBytes {
		return FSReadResult{}, domain.NewError("FS_FILE_TOO_LARGE", fmt.Sprintf("file size %d exceeds %d-byte fs_read limit", fi.Size(), MaxFSReadBytes))
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		return FSReadResult{}, err
	}
	if bytes.IndexByte(data, 0x00) >= 0 || !utf8.Valid(data) {
		return FSReadResult{}, domain.NewError("FS_NOT_UTF8", "fs_read refuses binary or non-UTF-8 file contents")
	}

	text := string(data)
	var lines []string
	if text != "" {
		trimmed := strings.TrimSuffix(text, "\n")
		lines = strings.Split(trimmed, "\n")
	}
	totalLines := len(lines)

	start := 1
	if in.StartLine > 0 {
		start = in.StartLine
	}
	end := totalLines
	if in.EndLine > 0 && in.EndLine < end {
		end = in.EndLine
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

	return FSReadResult{
		Kind:       "file",
		Workspace:  wsDir,
		Path:       targetPath,
		RelPath:    filepath.ToSlash(rel),
		SizeBytes:  len(data),
		TotalLines: totalLines,
		StartLine:  start,
		EndLine:    end,
		Content:    sliced,
	}, nil
}

// FSEdit creates a new regular file or atomically replaces an exact unique block inside workspace_roots.
func (m *Manager) FSEdit(ctx context.Context, in FSEditInput) (FSEditResult, error) {
	if !utf8.ValidString(in.Replacement) || !utf8.ValidString(in.Target) {
		return FSEditResult{}, domain.NewError("FS_NOT_UTF8", "target and replacement must be valid UTF-8")
	}

	targetPath, wsDir, err := m.ResolveEditTarget(ctx, in.Workspace, in.RelPath)
	if err != nil {
		return FSEditResult{}, err
	}
	rel, _ := filepath.Rel(wsDir, targetPath)

	if in.Create {
		if _, err := os.Lstat(targetPath); err == nil {
			return FSEditResult{}, domain.NewError("FS_ALREADY_EXISTS", fmt.Sprintf("file %q already exists; set create=false to edit an existing file", in.RelPath))
		} else if !errors.Is(err, os.ErrNotExist) {
			return FSEditResult{}, err
		}

		parent := filepath.Dir(targetPath)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return FSEditResult{}, fmt.Errorf("create parent directories: %w", err)
		}
		f, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				return FSEditResult{}, domain.NewError("FS_ALREADY_EXISTS", "file already exists")
			}
			return FSEditResult{}, err
		}
		contentBytes := []byte(in.Replacement)
		if _, err := f.Write(contentBytes); err != nil {
			_ = f.Close()
			_ = os.Remove(targetPath)
			return FSEditResult{}, err
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return FSEditResult{}, err
		}
		if err := f.Close(); err != nil {
			return FSEditResult{}, err
		}
		return FSEditResult{
			Action:    "created",
			Workspace: wsDir,
			Path:      targetPath,
			RelPath:   filepath.ToSlash(rel),
			SizeBytes: len(contentBytes),
		}, nil
	}

	if in.Target == "" {
		return FSEditResult{}, domain.NewError("FS_INVALID_TARGET", "target must be non-empty when create is false")
	}

	fi, err := os.Lstat(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FSEditResult{}, domain.NewError("FS_NOT_FOUND", fmt.Sprintf("file %q does not exist", in.RelPath))
		}
		return FSEditResult{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return FSEditResult{}, domain.NewError("WORKSPACE_OUTSIDE_ROOTS", fmt.Sprintf("refusing to edit non-regular or symlinked file %q", in.RelPath))
	}

	origBytes, err := os.ReadFile(targetPath)
	if err != nil {
		return FSEditResult{}, err
	}
	if !utf8.Valid(origBytes) {
		return FSEditResult{}, domain.NewError("FS_NOT_UTF8", "cannot apply text block edit to non-UTF-8 file")
	}
	origText := string(origBytes)

	matches := strings.Count(origText, in.Target)
	if matches == 0 {
		return FSEditResult{}, domain.NewError("FS_TARGET_NOT_FOUND", fmt.Sprintf("target block was not found in %q", in.RelPath))
	}
	if matches > 1 {
		return FSEditResult{}, domain.NewError("FS_TARGET_AMBIGUOUS", fmt.Sprintf("target block matched %d locations in %q; supply a larger unique block", matches, in.RelPath))
	}

	updated := strings.Replace(origText, in.Target, in.Replacement, 1)
	if err := writeFileAtomicPerm(targetPath, []byte(updated), fi.Mode().Perm()); err != nil {
		return FSEditResult{}, err
	}

	return FSEditResult{
		Action:    "edited",
		Workspace: wsDir,
		Path:      targetPath,
		RelPath:   filepath.ToSlash(rel),
		SizeBytes: len(updated),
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
