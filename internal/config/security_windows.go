//go:build windows

package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	aclSizeInformation = 2
)

var (
	advapi32DLL           = windows.NewLazySystemDLL("advapi32.dll")
	procGetAclInformation = advapi32DLL.NewProc("GetAclInformation")
	procGetAce            = advapi32DLL.NewProc("GetAce")

	renameRetryDelays = []time.Duration{
		10 * time.Millisecond,
		20 * time.Millisecond,
		25 * time.Millisecond,
	}
)

type aclSizeInfo struct {
	AceCount      uint32
	AclBytesInUse uint32
	AclBytesFree  uint32
}

// SocketPath returns the deterministic Windows Named Pipe endpoint for <TETHER_HOME>.
func SocketPath(home string) string {
	clean := strings.ToLower(filepath.Clean(home))
	sum := sha256.Sum256([]byte(clean))
	return `\\.\pipe\tether-` + hex.EncodeToString(sum[:])[:16]
}

// ValidateSocketBudget verifies home is absolute and returns the resolved Windows Named Pipe endpoint and byte length.
func ValidateSocketBudget(home string) (string, int, error) {
	if !filepath.IsAbs(home) {
		return "", 0, fmt.Errorf("tether home must be an absolute path: %q", home)
	}
	pipe := SocketPath(filepath.Clean(home))
	return pipe, len(pipe), nil
}

// SocketBudgetDoctorSummary formats the platform Named Pipe endpoint doctor check summary and remediation.
func SocketBudgetDoctorSummary(home string) (ok bool, summary string, remediation string) {
	pipe, pipeBytes, err := ValidateSocketBudget(home)
	if err != nil {
		return false, err.Error(), "Set TETHER_HOME to an absolute directory path."
	}
	return true, fmt.Sprintf("resolved Named Pipe endpoint %s is %d bytes (owner-SID SDDL DACL protected)", pipe, pipeBytes), ""
}

// StatePermissionsDoctorSummary formats the passing state.permissions check summary on Windows.
func StatePermissionsDoctorSummary(homeExists bool) string {
	if homeExists {
		return "state root and configuration verified (NTFS Protected DACL: current user + SYSTEM only, inheritance disabled; read-only probe)"
	}
	return "state root absent or NTFS Protected DACL (current user + SYSTEM only, inheritance disabled; read-only probe)"
}

// StatePermissionsDoctorRemediation formats the remediation guidance for failed state.permissions checks on Windows.
func StatePermissionsDoctorRemediation(home string) string {
	return fmt.Sprintf("Repair %s NTFS Protected DACL (current user + SYSTEM only, inheritance disabled, no reparse points) and validate config.yaml.", home)
}

func currentUserAndSystemSIDs() (userSID *windows.SID, systemSID *windows.SID, err error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, nil, fmt.Errorf("get current process token user: %w", err)
	}
	if tu == nil || tu.User.Sid == nil {
		return nil, nil, errors.New("current process token returned nil user SID")
	}
	sysSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return nil, nil, fmt.Errorf("create SYSTEM well-known SID: %w", err)
	}
	return tu.User.Sid, sysSID, nil
}

func makeProtectedSecurityAttributes(isDir bool) (*windows.SecurityAttributes, error) {
	userSID, _, err := currentUserAndSystemSIDs()
	if err != nil {
		return nil, err
	}
	sidStr := userSID.String()
	var sddl string
	if isDir {
		sddl = fmt.Sprintf("O:%sD:P(A;OICI;GA;;;SY)(A;OICI;GA;;;%s)", sidStr, sidStr)
	} else {
		sddl = fmt.Sprintf("O:%sD:P(A;;GA;;;SY)(A;;GA;;;%s)", sidStr, sidStr)
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, fmt.Errorf("parse SDDL %q: %w", sddl, err)
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}, nil
}

func applyProtectedDACL(path string, isDir bool) error {
	userSID, _, err := currentUserAndSystemSIDs()
	if err != nil {
		return err
	}
	sidStr := userSID.String()
	var sddl string
	if isDir {
		sddl = fmt.Sprintf("D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;%s)", sidStr)
	} else {
		sddl = fmt.Sprintf("D:P(A;;GA;;;SY)(A;;GA;;;%s)", sidStr)
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse DACL SDDL %q: %w", sddl, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("extract DACL from SDDL: %w", err)
	}
	if dacl == nil {
		return errors.New("parsed SDDL produced nil DACL")
	}
	err = windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
	runtime.KeepAlive(sd)
	if err != nil {
		return fmt.Errorf("set protected DACL on %s: %w", path, err)
	}
	return nil
}

// VerifyOwnerSID verifies that an NTFS object's owner SID matches either the current user or Local SYSTEM.
func VerifyOwnerSID(owner, currentUser, system *windows.SID) error {
	if owner == nil || !owner.IsValid() {
		return errors.New("owner SID is nil or invalid")
	}
	if currentUser != nil && currentUser.IsValid() && owner.Equals(currentUser) {
		return nil
	}
	if system != nil && system.IsValid() && owner.Equals(system) {
		return nil
	}
	return fmt.Errorf("owner SID %s does not match current user or SYSTEM", owner.String())
}

func verifyProtectedDACLReadOnly(path string) error {
	isReparse, err := IsReparseOrSymlink(path)
	if err != nil {
		return err
	}
	if isReparse {
		return fmt.Errorf("path %s must not be a symlink or reparse point", path)
	}

	userSID, systemSID, err := currentUserAndSystemSIDs()
	if err != nil {
		return err
	}

	sd, err := windows.GetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION,
	)
	if err != nil {
		return fmt.Errorf("query security descriptor for %s: %w", path, err)
	}
	if sd == nil {
		return fmt.Errorf("path %s returned nil security descriptor", path)
	}
	defer runtime.KeepAlive(sd)

	ownerSID, _, err := sd.Owner()
	if err != nil {
		return fmt.Errorf("extract owner SID for %s: %w", path, err)
	}
	if err := VerifyOwnerSID(ownerSID, userSID, systemSID); err != nil {
		return fmt.Errorf("path %s %w", path, err)
	}

	ctrl, _, err := sd.Control()
	if err != nil {
		return fmt.Errorf("read security descriptor control for %s: %w", path, err)
	}
	if ctrl&windows.SE_DACL_PROTECTED == 0 {
		return fmt.Errorf("path %s does not have a protected DACL (NTFS inheritance must be disabled)", path)
	}

	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("extract DACL for %s: %w", path, err)
	}
	if dacl == nil {
		return fmt.Errorf("path %s has a null DACL (grants full access to Everyone)", path)
	}

	var sizeInfo aclSizeInfo
	r1, _, callErr := procGetAclInformation.Call(
		uintptr(unsafe.Pointer(dacl)),
		uintptr(unsafe.Pointer(&sizeInfo)),
		unsafe.Sizeof(sizeInfo),
		aclSizeInformation,
	)
	if r1 == 0 {
		return fmt.Errorf("GetAclInformation %s: %w", path, callErr)
	}

	for i := uint32(0); i < sizeInfo.AceCount; i++ {
		var acePtr unsafe.Pointer
		r1, _, callErr := procGetAce.Call(
			uintptr(unsafe.Pointer(dacl)),
			uintptr(i),
			uintptr(unsafe.Pointer(&acePtr)),
		)
		if r1 == 0 || acePtr == nil {
			return fmt.Errorf("GetAce[%d] %s: %w", i, path, callErr)
		}
		hdr := (*windows.ACE_HEADER)(acePtr)
		switch hdr.AceType {
		case windows.ACCESS_ALLOWED_ACE_TYPE:
			sid := (*windows.SID)(unsafe.Add(acePtr, unsafe.Offsetof(windows.ACCESS_ALLOWED_ACE{}.SidStart)))
			if !sid.IsValid() {
				return fmt.Errorf("path %s contains an invalid ACE SID", path)
			}
			if !sid.Equals(userSID) && !sid.Equals(systemSID) {
				return fmt.Errorf("path %s grants access to unauthorized SID %s (expected only current user %s and SYSTEM)", path, sid.String(), userSID.String())
			}
		case windows.ACCESS_DENIED_ACE_TYPE:
			// Explicit deny ACEs restrict access and do not grant unauthorized principals access.
		default:
			return fmt.Errorf("path %s contains unsupported ACE type %d", path, hdr.AceType)
		}
	}
	return nil
}

// VerifySecretFileReadOnly verifies path is a non-reparse regular file with a Protected DACL (current user + SYSTEM only).
// Returns the raw os.ErrNotExist error when path is absent.
func VerifySecretFileReadOnly(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	isReparse, err := IsReparseOrSymlink(path)
	if err != nil {
		return err
	}
	if isReparse {
		return fmt.Errorf("file %s must not be a symlink or reparse point", path)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("file %s must be a non-symlink regular file", path)
	}
	return verifyProtectedDACLReadOnly(path)
}

// CreateFileExclusive0600 creates targetPath exclusively with a Protected File DACL, preserving os.ErrExist when present.
func CreateFileExclusive0600(targetPath string, content []byte) error {
	sa, err := makeProtectedSecurityAttributes(false)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(targetPath)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ,
		sa,
		windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	runtime.KeepAlive(sa)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_EXISTS) || errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return &os.PathError{Op: "open", Path: targetPath, Err: os.ErrExist}
		}
		return &os.PathError{Op: "open", Path: targetPath, Err: err}
	}
	f := os.NewFile(uintptr(h), targetPath)
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = os.Remove(targetPath)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// OpenFileAppend0600 verifies targetPath is not a reparse point or non-regular file and opens it for Protected-DACL append.
func OpenFileAppend0600(targetPath string) (*os.File, error) {
	isReparse, err := IsReparseOrSymlink(targetPath)
	if err == nil {
		if isReparse {
			return nil, fmt.Errorf("refusing non-regular file path %s", targetPath)
		}
		fi, statErr := os.Lstat(targetPath)
		if statErr != nil {
			return nil, statErr
		}
		if !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("refusing non-regular file path %s", targetPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	sa, err := makeProtectedSecurityAttributes(false)
	if err != nil {
		return nil, err
	}
	p, err := windows.UTF16PtrFromString(targetPath)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		p,
		windows.FILE_APPEND_DATA|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		sa,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	runtime.KeepAlive(sa)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: targetPath, Err: err}
	}
	if err := applyProtectedDACL(targetPath, false); err != nil {
		_ = windows.CloseHandle(h)
		return nil, err
	}
	return os.NewFile(uintptr(h), targetPath), nil
}

// OpenLockFile0600 refuses a reparse or directory lock path and opens or creates it read-write with a Protected File DACL.
func OpenLockFile0600(lockPath string) (*os.File, error) {
	isReparse, err := IsReparseOrSymlink(lockPath)
	if err == nil {
		if isReparse {
			return nil, fmt.Errorf("refusing symlinked lock file %s", lockPath)
		}
		fi, statErr := os.Lstat(lockPath)
		if statErr != nil {
			return nil, statErr
		}
		if fi.IsDir() {
			return nil, fmt.Errorf("refusing directory lock path %s", lockPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	sa, err := makeProtectedSecurityAttributes(false)
	if err != nil {
		return nil, fmt.Errorf("build lock file DACL: %w", err)
	}
	p, err := windows.UTF16PtrFromString(lockPath)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		sa,
		windows.OPEN_ALWAYS,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	runtime.KeepAlive(sa)
	if err != nil {
		return nil, fmt.Errorf("open lock file %s: %w", lockPath, err)
	}
	if err := applyProtectedDACL(lockPath, false); err != nil {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("protect lock file DACL: %w", err)
	}
	return os.NewFile(uintptr(h), lockPath), nil
}

// VerifyHomeReadOnly performs a strictly non-mutating check across <TETHER_HOME> and known state paths.
func VerifyHomeReadOnly(home string) error {
	if !filepath.IsAbs(home) {
		return fmt.Errorf("tether home must be an absolute path: %q", home)
	}
	home = filepath.Clean(home)
	fi, err := os.Lstat(home)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat %s: %w", home, err)
	}
	if isReparse, rerr := IsReparseOrSymlink(home); rerr != nil {
		return fmt.Errorf("stat %s: %w", home, rerr)
	} else if isReparse {
		return fmt.Errorf("tether home %s must not be a symlink or reparse point", home)
	}
	if !fi.IsDir() {
		return fmt.Errorf("tether home %s is not a directory", home)
	}
	if err := verifyProtectedDACLReadOnly(home); err != nil {
		return err
	}

	knownDirs := []string{
		RunDir(home),
		LogsDir(home),
		RoomsLogDir(home),
		OAuthDir(home),
		StateDir(home),
	}
	for _, d := range knownDirs {
		dfi, err := os.Lstat(d)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat %s: %w", d, err)
		}
		if isReparse, rerr := IsReparseOrSymlink(d); rerr != nil {
			return fmt.Errorf("stat %s: %w", d, rerr)
		} else if isReparse {
			return fmt.Errorf("state directory %s must not be a symlink or reparse point", d)
		}
		if !dfi.IsDir() {
			return fmt.Errorf("state path %s must be a directory", d)
		}
		if err := verifyProtectedDACLReadOnly(d); err != nil {
			return err
		}
	}

	// Omit SocketPath(home): on Windows it is a Named Pipe (\\.\pipe\...), not a filesystem entry.
	knownFiles := []string{
		ConfigPath(home),
		OAuthClientPath(home),
		OAuthPasswordPath(home),
		AuditLogPath(home),
		LockPath(home),
		PIDPath(home),
	}
	for _, f := range knownFiles {
		ffi, err := os.Lstat(f)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat %s: %w", f, err)
		}
		if isReparse, rerr := IsReparseOrSymlink(f); rerr != nil {
			return fmt.Errorf("stat %s: %w", f, rerr)
		} else if isReparse {
			return fmt.Errorf("state file %s must not be a symlink or reparse point", f)
		}
		if !ffi.Mode().IsRegular() {
			return fmt.Errorf("state file %s must be a regular file", f)
		}
		if err := verifyProtectedDACLReadOnly(f); err != nil {
			return err
		}
	}
	return nil
}

func ensureSecureDir(dir string) error {
	isReparse, err := IsReparseOrSymlink(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat %s: %w", dir, err)
		}
		if parent := filepath.Dir(dir); parent != "" && parent != dir {
			if mkErr := os.MkdirAll(parent, 0o700); mkErr != nil {
				return fmt.Errorf("mkdir parent %s: %w", parent, mkErr)
			}
		}
		sa, saErr := makeProtectedSecurityAttributes(true)
		if saErr != nil {
			return saErr
		}
		p, pErr := windows.UTF16PtrFromString(dir)
		if pErr != nil {
			return pErr
		}
		createErr := windows.CreateDirectory(p, sa)
		runtime.KeepAlive(sa)
		if createErr != nil && !errors.Is(createErr, windows.ERROR_ALREADY_EXISTS) {
			return fmt.Errorf("mkdir %s: %w", dir, createErr)
		}
		// Never call applyProtectedDACL before IsReparseOrSymlink: CreateDirectory already applies
		// the Protected DACL atomically on creation, while ERROR_ALREADY_EXISTS may be a raced junction.
		isReparse, err = IsReparseOrSymlink(dir)
		if err != nil {
			return fmt.Errorf("verify %s: %w", dir, err)
		}
	}
	if isReparse {
		return fmt.Errorf("directory %s must not be a symlink or reparse point", dir)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("stat %s: %w", dir, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("path %s is not a directory", dir)
	}
	return verifyProtectedDACLReadOnly(dir)
}

func renameWithRetry(oldPath, newPath string) error {
	var err error
	for attempt := 0; attempt <= len(renameRetryDelays); attempt++ {
		err = os.Rename(oldPath, newPath)
		if err == nil {
			return nil
		}
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return err
		}
		if attempt < len(renameRetryDelays) {
			time.Sleep(renameRetryDelays[attempt])
		}
	}
	return err
}

func rejectReparseOrDir(targetPath string) error {
	isReparse, err := IsReparseOrSymlink(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if isReparse {
		return fmt.Errorf("refusing to overwrite symlink %s", targetPath)
	}
	fi, err := os.Lstat(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("refusing to overwrite directory %s", targetPath)
	}
	return nil
}

func makeOwnerOnlySecurityAttributes() (*windows.SecurityAttributes, error) {
	userSID, _, err := currentUserAndSystemSIDs()
	if err != nil {
		return nil, err
	}
	sddl := "O:" + userSID.String()
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, fmt.Errorf("parse owner SDDL %q: %w", sddl, err)
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}, nil
}

func createTempFileWithSA(dir, prefix string, sa *windows.SecurityAttributes) (*os.File, string, error) {
	var rnd [16]byte
	const maxAttempts = 16
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if _, err := rand.Read(rnd[:]); err != nil {
			return nil, "", fmt.Errorf("generate temp suffix: %w", err)
		}
		tmpName := filepath.Join(dir, prefix+hex.EncodeToString(rnd[:]))
		p, err := windows.UTF16PtrFromString(tmpName)
		if err != nil {
			return nil, "", err
		}
		h, err := windows.CreateFile(
			p,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0,
			sa,
			windows.CREATE_NEW,
			windows.FILE_ATTRIBUTE_NORMAL,
			0,
		)
		runtime.KeepAlive(sa)
		if err == nil {
			return os.NewFile(uintptr(h), tmpName), tmpName, nil
		}
		if errors.Is(err, windows.ERROR_FILE_EXISTS) || errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			continue
		}
		return nil, "", &os.PathError{Op: "open", Path: tmpName, Err: err}
	}
	return nil, "", fmt.Errorf("create temp file in %s: exceeded %d collision retries: %w", dir, maxAttempts, os.ErrExist)
}

func createProtectedTempFile(dir string) (*os.File, string, error) {
	sa, err := makeProtectedSecurityAttributes(false)
	if err != nil {
		return nil, "", err
	}
	return createTempFileWithSA(dir, ".tmp-", sa)
}

func createOwnedTempFile(dir string) (*os.File, string, error) {
	sa, err := makeOwnerOnlySecurityAttributes()
	if err != nil {
		return nil, "", err
	}
	return createTempFileWithSA(dir, ".tether-edit-", sa)
}

// WriteFileAtomic0600 writes content atomically to a non-reparse regular file with a Protected File DACL inside dir.
func WriteFileAtomic0600(targetPath string, content []byte) error {
	if err := rejectReparseOrDir(targetPath); err != nil {
		return err
	}

	dir := filepath.Dir(targetPath)
	tmp, tmpName, err := createProtectedTempFile(dir)
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := renameWithRetry(tmpName, targetPath); err != nil {
		return fmt.Errorf("rename %s: %w", targetPath, err)
	}
	cleanup = false
	return nil
}

// WriteFileAtomicPerm writes content atomically to a non-reparse regular targetPath on Windows,
// preserving any existing target DACL and protection flags before writing content.
func WriteFileAtomicPerm(targetPath string, content []byte, perm os.FileMode) error {
	if err := rejectReparseOrDir(targetPath); err != nil {
		return err
	}

	var (
		existingSD   *windows.SECURITY_DESCRIPTOR
		existingDACL *windows.ACL
		existingCtrl windows.SECURITY_DESCRIPTOR_CONTROL
	)
	if _, statErr := os.Lstat(targetPath); statErr == nil {
		sd, sdErr := windows.GetNamedSecurityInfo(
			targetPath,
			windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION,
		)
		if sdErr != nil {
			return fmt.Errorf("read existing DACL for %s: %w", targetPath, sdErr)
		}
		if sd != nil {
			existingSD = sd
			defer runtime.KeepAlive(existingSD)
			ctrl, _, ctrlErr := sd.Control()
			if ctrlErr != nil {
				return fmt.Errorf("read security descriptor control for %s: %w", targetPath, ctrlErr)
			}
			dacl, _, daclErr := sd.DACL()
			if daclErr != nil {
				return fmt.Errorf("extract DACL for %s: %w", targetPath, daclErr)
			}
			existingCtrl = ctrl
			existingDACL = dacl
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}

	dir := filepath.Dir(targetPath)
	var (
		tmp     *os.File
		tmpName string
		err     error
	)
	if existingDACL != nil {
		tmp, tmpName, err = createProtectedTempFile(dir)
	} else {
		tmp, tmpName, err = createOwnedTempFile(dir)
	}
	if err != nil {
		return err
	}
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
	if existingDACL != nil {
		secInfo := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
		if existingCtrl&windows.SE_DACL_PROTECTED != 0 {
			secInfo |= windows.PROTECTED_DACL_SECURITY_INFORMATION
		} else {
			secInfo |= windows.UNPROTECTED_DACL_SECURITY_INFORMATION
		}
		if setErr := windows.SetNamedSecurityInfo(
			tmpName,
			windows.SE_FILE_OBJECT,
			secInfo,
			nil,
			nil,
			existingDACL,
			nil,
		); setErr != nil {
			_ = tmp.Close()
			return fmt.Errorf("preserve DACL on temp file for %s: %w", targetPath, setErr)
		}
		runtime.KeepAlive(existingSD)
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
	if err := renameWithRetry(tmpName, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ShortTempDir returns the Windows temporary directory base for isolated tests.
func ShortTempDir() string {
	return os.TempDir()
}
