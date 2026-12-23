package tide

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"tether/skills"
)

const (
	TreeDigestPrefix = "tide-tree-sha256/v1"
)

// SkillTreeUnsafeError signals an unsafe non-regular entry (symlink, FIFO, socket, device) inside a skill tree.
type SkillTreeUnsafeError struct {
	Path   string
	Reason string
}

func (e *SkillTreeUnsafeError) Error() string {
	return fmt.Sprintf("%s: %s (%s)", ErrSkillTreeUnsafe, e.Reason, e.Path)
}

// IsSkillTreeUnsafe reports whether err is a SKILL_TREE_UNSAFE violation.
func IsSkillTreeUnsafe(err error) bool {
	var target *SkillTreeUnsafeError
	return errors.As(err, &target)
}

// TreeEntry represents one regular file hashed by tide-tree-sha256/v1.
type TreeEntry struct {
	RelPath string
	IsExec  bool
	Content []byte
}

// ComputeTreeDigest computes `tide-tree-sha256/v1:<64-hex>` over regular file entries.
func ComputeTreeDigest(entries []TreeEntry) (string, error) {
	sorted := make([]TreeEntry, 0, len(entries))
	for _, entry := range entries {
		clean := strings.TrimPrefix(entry.RelPath, "./")
		if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, "\\") {
			return "", &SkillTreeUnsafeError{Path: entry.RelPath, Reason: "invalid relative skill path"}
		}
		if path.Base(clean) == ".DS_Store" {
			continue
		}
		sorted = append(sorted, TreeEntry{
			RelPath: clean,
			IsExec:  entry.IsExec,
			Content: entry.Content,
		})
	}

	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].RelPath < sorted[j].RelPath
	})

	for i := 1; i < len(sorted); i++ {
		if sorted[i-1].RelPath == sorted[i].RelPath {
			return "", &SkillTreeUnsafeError{Path: sorted[i].RelPath, Reason: "duplicate relative path"}
		}
	}

	h := sha256.New()
	_, _ = h.Write([]byte(TreeDigestPrefix))
	_, _ = h.Write([]byte{0x00})

	var lenBuf [8]byte
	for _, entry := range sorted {
		pathBytes := []byte(entry.RelPath)
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(pathBytes)))
		_, _ = h.Write(lenBuf[:])
		_, _ = h.Write(pathBytes)

		if entry.IsExec {
			_, _ = h.Write([]byte{0x01})
		} else {
			_, _ = h.Write([]byte{0x00})
		}

		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(entry.Content)))
		_, _ = h.Write(lenBuf[:])

		fileSum := sha256.Sum256(entry.Content)
		_, _ = h.Write(fileSum[:])
	}

	return TreeDigestPrefix + ":" + hex.EncodeToString(h.Sum(nil)), nil
}

// DigestDir walks an on-disk skill tree without following symlinks and returns its tide-tree-sha256/v1 digest.
func DigestDir(root string) (string, error) {
	cleaned := filepath.Clean(root)
	info, err := os.Lstat(cleaned)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", &SkillTreeUnsafeError{Path: cleaned, Reason: "skill root must be a non-symlink directory"}
	}
	root = cleaned

	var entries []TreeEntry
	var walk func(absDir, relDir string) error
	walk = func(absDir, relDir string) error {
		dirEntries, err := os.ReadDir(absDir)
		if err != nil {
			return err
		}
		for _, de := range dirEntries {
			name := de.Name()
			childAbs := filepath.Join(absDir, name)
			childRel := name
			if relDir != "" {
				childRel = relDir + "/" + name
			}

			fi, err := os.Lstat(childAbs)
			if err != nil {
				return err
			}
			mode := fi.Mode()
			if mode&os.ModeSymlink != 0 {
				return &SkillTreeUnsafeError{Path: childRel, Reason: "symlink prohibited in skill tree"}
			}
			if mode.IsDir() {
				if err := walk(childAbs, childRel); err != nil {
					return err
				}
				continue
			}
			if !mode.IsRegular() {
				return &SkillTreeUnsafeError{Path: childRel, Reason: "non-regular file prohibited in skill tree"}
			}
			if name == ".DS_Store" {
				continue
			}
			content, err := os.ReadFile(childAbs)
			if err != nil {
				return err
			}
			entries = append(entries, TreeEntry{
				RelPath: childRel,
				IsExec:  (mode.Perm() & 0o111) != 0,
				Content: content,
			})
		}
		return nil
	}

	if err := walk(root, ""); err != nil {
		return "", err
	}
	return ComputeTreeDigest(entries)
}

// DigestEmbedFS computes the tide-tree-sha256/v1 digest entirely in memory from an embed.FS subtree.
func DigestEmbedFS(fsys fs.FS, root string) (string, error) {
	var entries []TreeEntry
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(p, root+"/")
		if path.Base(rel) == ".DS_Store" {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		entries = append(entries, TreeEntry{
			RelPath: rel,
			IsExec:  false,
			Content: data,
		})
		return nil
	})
	if err != nil {
		return "", err
	}
	return ComputeTreeDigest(entries)
}

var (
	embeddedDigestOnce sync.Once
	embeddedDigestVal  string
)

// EmbeddedUseTetherDigest returns the zero-IO tide-tree-sha256/v1 digest for skills/use-tether.
func EmbeddedUseTetherDigest() string {
	embeddedDigestOnce.Do(func() {
		d, err := DigestEmbedFS(skills.UseTetherFS, "use-tether")
		if err != nil {
			panic(fmt.Sprintf("failed to compute embedded use-tether digest: %v", err))
		}
		embeddedDigestVal = d
	})
	return embeddedDigestVal
}
