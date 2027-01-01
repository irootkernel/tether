//go:build windows

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

const volumeNameDOS uint32 = 0x0

func wrapWindowsNotExist(op, path string, err error) error {
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return fmt.Errorf("%s %s: %w (%v)", op, path, os.ErrNotExist, err)
	}
	return &os.PathError{Op: op, Path: path, Err: err}
}

// IsReparseOrSymlink reports whether path has the NTFS FILE_ATTRIBUTE_REPARSE_POINT attribute (symlinks, junctions, mount points).
func IsReparseOrSymlink(path string) (bool, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return false, wrapWindowsNotExist("GetFileAttributes", path, err)
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}

// ResolveRealPath resolves symlinks, junctions, and 8.3 short names via GetFinalPathNameByHandle and returns a cleaned canonical DOS path.
func ResolveRealPath(path string) (string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(
		p,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS,
		0,
	)
	if err != nil {
		return "", wrapWindowsNotExist("CreateFile", path, err)
	}
	defer func() { _ = windows.CloseHandle(h) }()

	buf := make([]uint16, windows.MAX_PATH)
	for attempt := 0; attempt < 4; attempt++ {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), volumeNameDOS)
		if err != nil {
			return "", &os.PathError{Op: "GetFinalPathNameByHandle", Path: path, Err: err}
		}
		if int(n) < len(buf) {
			resolved := stripExtendedPathPrefix(windows.UTF16ToString(buf[:n]))
			return filepath.Clean(resolved), nil
		}
		buf = make([]uint16, int(n)+1)
	}
	return "", fmt.Errorf("GetFinalPathNameByHandle %s: path length changed repeatedly", path)
}

func stripExtendedPathPrefix(p string) string {
	if len(p) >= 8 && strings.EqualFold(p[:8], `\\?\UNC\`) {
		return `\\` + p[8:]
	}
	if strings.HasPrefix(p, `\\?\`) {
		return p[4:]
	}
	return p
}

// IsWithinRoots reports whether realTarget lies at or strictly beneath any canonical root (case-insensitive on Windows).
func IsWithinRoots(realTarget string, canonicalRoots []string) bool {
	target := strings.ToLower(filepath.Clean(realTarget))
	for _, root := range canonicalRoots {
		cleanRoot := strings.ToLower(filepath.Clean(root))
		if target == cleanRoot {
			return true
		}
		prefix := cleanRoot
		if !strings.HasSuffix(prefix, `\`) {
			prefix += `\`
		}
		if strings.HasPrefix(target, prefix) {
			return true
		}
	}
	return false
}

// SamePath reports whether two cleaned paths match on Windows (case-insensitive path equality).
func SamePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// IsFilesystemRoot reports whether cleanPath is a Windows drive root (e.g. C:\, \) or UNC root (\\server, \\server\share).
func IsFilesystemRoot(cleanPath string) bool {
	p := filepath.Clean(cleanPath)
	if p == "" || p == "." {
		return false
	}
	if filepath.Dir(p) == p {
		return true
	}
	if vol := filepath.VolumeName(p); vol != "" {
		if strings.EqualFold(strings.TrimRight(p, `\`), strings.TrimRight(vol, `\`)) {
			return true
		}
	}
	if strings.HasPrefix(p, `\\`) {
		rest := strings.TrimPrefix(p, `\\`)
		if rest == "" || !strings.Contains(rest, `\`) {
			return true
		}
	}
	return false
}

// SensitiveHomeSubdirs returns sensitive user-home subdirectories blocked from workspace_roots on Windows.
func SensitiveHomeSubdirs() []string {
	return []string{".ssh", ".gnupg", ".aws", ".root-kernel", "AppData"}
}
