//go:build darwin

package config

import (
	"os"
	"path/filepath"
	"strings"
)

// IsReparseOrSymlink reports whether path is a symbolic link via os.Lstat.
func IsReparseOrSymlink(path string) (bool, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	return fi.Mode()&os.ModeSymlink != 0, nil
}

// ResolveRealPath evaluates symlinks and returns a cleaned canonical path.
func ResolveRealPath(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(real), nil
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

// SamePath reports whether two cleaned paths match on darwin (case-sensitive path equality).
func SamePath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

// IsFilesystemRoot reports whether cleanPath is the darwin filesystem root "/".
func IsFilesystemRoot(cleanPath string) bool {
	return cleanPath == string(filepath.Separator)
}

// SensitiveHomeSubdirs returns sensitive user-home subdirectories blocked from workspace_roots.
func SensitiveHomeSubdirs() []string {
	return []string{".ssh", ".gnupg", ".aws", ".root-kernel"}
}
