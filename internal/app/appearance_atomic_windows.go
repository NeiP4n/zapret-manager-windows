//go:build windows

package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const appearanceShares = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

// Test-only race barrier. It is called after the legacy path guard but before
// any native handle-based file operation. Production leaves it nil.
var appearanceBeforeHandleOperation func(string)

type appearanceRenameInfo struct {
	ReplaceIfExists uint32
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [1]uint16
}

func appearanceValidateDirHandle(h windows.Handle) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("Windows reparse point rejected on directory handle")
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("expected directory handle")
	}
	return nil
}

// appearanceNativePath rejects UNC/device/relative paths. Its first anchor
// is the volume root, not a path string whose parents may be swapped.
func appearanceNativePath(path string) (string, []string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", nil, err
	}
	base, err := filepath.Abs(Base)
	if err != nil {
		return "", nil, err
	}
	rel, err := filepath.Rel(base, abs)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", nil, fmt.Errorf("unsafe appearance path: %s", path)
	}
	vol := filepath.VolumeName(abs)
	if len(vol) != 2 || vol[1] != ':' || !strings.EqualFold(filepath.VolumeName(base), vol) {
		return "", nil, fmt.Errorf("unsupported appearance volume: %s", path)
	}
	parent := filepath.Dir(abs)
	tail := strings.TrimPrefix(parent, vol+"\\")
	if tail == parent {
		return "", nil, fmt.Errorf("invalid volume-relative path")
	}
	if tail == "" {
		return vol, nil, nil
	}
	parts := strings.Split(tail, "\\")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "\\/:") || strings.TrimRight(part, ". ") != part {
			return "", nil, fmt.Errorf("unsafe appearance directory segment: %q", part)
		}
	}
	return vol, parts, nil
}

func appearanceNTChild(parent windows.Handle, name string, access, disposition, options uint32) (windows.Handle, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "\\/:") || strings.TrimRight(name, ". ") != name {
		return 0, fmt.Errorf("invalid NT name %q", name)
	}
	u, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, err
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: parent, ObjectName: u, Attributes: windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var ios windows.IO_STATUS_BLOCK
	var h windows.Handle
	err = windows.NtCreateFile(&h, access, &oa, &ios, nil, windows.FILE_ATTRIBUTE_NORMAL, appearanceShares, disposition, options, 0, 0)
	if err != nil {
		return 0, err
	}
	return h, nil
}

func appearanceOpenVolume(vol string) (windows.Handle, error) {
	ptr, err := windows.UTF16PtrFromString(vol + "\\")
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(ptr,
		windows.FILE_TRAVERSE|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		appearanceShares, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, err
	}
	if err = appearanceValidateDirHandle(h); err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func appearanceOpenChildDirectory(parent windows.Handle, name string, create bool) (windows.Handle, error) {
	opts := uint32(windows.FILE_DIRECTORY_FILE | windows.FILE_OPEN_REPARSE_POINT | windows.FILE_SYNCHRONOUS_IO_NONALERT)
	full := uint32(windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE | windows.SYNCHRONIZE)
	minimal := uint32(windows.FILE_TRAVERSE | windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE)
	h, err := appearanceNTChild(parent, name, full, windows.FILE_OPEN, opts)
	if err != nil {
		h, err = appearanceNTChild(parent, name, minimal, windows.FILE_OPEN, opts)
	}
	if err != nil && create {
		h, err = appearanceNTChild(parent, name, full, windows.FILE_CREATE, opts)
	}
	if err != nil {
		return 0, err
	}
	if err = appearanceValidateDirHandle(h); err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

// Every directory component is opened relative to the *previous handle*;
// no later rename of any ancestor can redirect a write to a junction target.
func appearanceOpenParent(path string, create bool) (windows.Handle, string, error) {
	vol, parts, err := appearanceNativePath(path)
	if err != nil {
		return 0, "", err
	}
	leaf := filepath.Base(path)
	if leaf == "" || leaf == "." || leaf == ".." || strings.ContainsAny(leaf, "\\/:") || strings.TrimRight(leaf, ". ") != leaf {
		return 0, "", fmt.Errorf("invalid appearance filename: %q", leaf)
	}
	h, err := appearanceOpenVolume(vol)
	if err != nil {
		return 0, "", err
	}
	for _, part := range parts {
		child, e := appearanceOpenChildDirectory(h, part, create)
		windows.CloseHandle(h)
		if e != nil {
			return 0, "", fmt.Errorf("cannot safely open directory %q: %w", part, e)
		}
		h = child
	}
	return h, leaf, nil
}

func appearanceDeleteHandle(h windows.Handle) error {
	var ios windows.IO_STATUS_BLOCK
	deleteInfo := [1]byte{1}
	return windows.NtSetInformationFile(h, &ios, &deleteInfo[0], 1, windows.FileDispositionInformation)
}

func appearanceCreateTemp(parent windows.Handle) (windows.Handle, error) {
	for tries := 0; tries < 8; tries++ {
		rnd := [12]byte{}
		if _, err := rand.Read(rnd[:]); err != nil {
			return 0, err
		}
		name := ".appearance-" + hex.EncodeToString(rnd[:]) + ".zmtmp"
		h, err := appearanceNTChild(parent, name,
			windows.FILE_GENERIC_WRITE|windows.FILE_READ_ATTRIBUTES|windows.DELETE|windows.SYNCHRONIZE,
			windows.FILE_CREATE,
			windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT)
		if err == nil {
			return h, nil
		}
	}
	return 0, fmt.Errorf("unable to create secure appearance temp file")
}

func appearanceRenameHandle(h, parent windows.Handle, target string) error {
	u, err := windows.UTF16FromString(target)
	if err != nil {
		return err
	}
	n := len(u) - 1
	var info appearanceRenameInfo
	offset := int(unsafe.Offsetof(info.FileName))
	buf := make([]byte, offset+n*2)
	head := (*appearanceRenameInfo)(unsafe.Pointer(&buf[0]))
	head.ReplaceIfExists = windows.FILE_RENAME_REPLACE_IF_EXISTS
	head.RootDirectory = parent
	head.FileNameLength = uint32(n * 2)
	dst := unsafe.Slice(&head.FileName[0], n)
	copy(dst, u[:n])
	var ios windows.IO_STATUS_BLOCK
	return windows.NtSetInformationFile(h, &ios, &buf[0], uint32(len(buf)), windows.FileRenameInformation)
}

func atomicAppearanceWrite(path string, data []byte, mode fs.FileMode) error {
	// A preliminary check remains useful for diagnostics; security rests on
	// NtCreateFile / NtSetInformationFile with anchored directory handles.
	if err := GuardAppearancePath(path); err != nil {
		return err
	}
	if appearanceBeforeHandleOperation != nil {
		appearanceBeforeHandleOperation(path)
	}
	parent, leaf, err := appearanceOpenParent(path, true)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(parent)
	h, err := appearanceCreateTemp(parent)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = appearanceDeleteHandle(h)
		}
		windows.CloseHandle(h)
	}()
	for off := 0; off < len(data); {
		var n uint32
		if err := windows.WriteFile(h, data[off:], &n, nil); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("short native appearance write")
		}
		off += int(n)
	}
	if err := windows.FlushFileBuffers(h); err != nil {
		return err
	}
	// Never resolve the destination as a path after this point. Windows
	// FILE_RENAME_INFORMATION is relative to the still-open parent handle.
	if appearanceBeforeAnchoredRename != nil {
		appearanceBeforeAnchoredRename(path)
	}
	if err := appearanceRenameHandle(h, parent, leaf); err != nil {
		return err
	}
	success = true
	return nil
}

func appearanceSecureRemove(path string) error {
	if err := GuardAppearancePath(path); err != nil {
		return err
	}
	if appearanceBeforeHandleOperation != nil {
		appearanceBeforeHandleOperation(path)
	}
	parent, leaf, err := appearanceOpenParent(path, false)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(parent)
	h, err := appearanceNTChild(parent, leaf,
		windows.DELETE|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_OPEN,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("refusing to delete reparse point %s", path)
	}
	return appearanceDeleteHandle(h)
}

// appearanceSecureRemoveDir opens every ancestor and the leaf directory
// relative to held Windows directory handles. Reparse-point leaves and
// ancestors are rejected before NT handle-based disposition.
func appearanceSecureRemoveDir(path string) error {
	if err := GuardAppearancePath(path); err != nil {
		return err
	}
	if appearanceBeforeHandleOperation != nil {
		appearanceBeforeHandleOperation(path)
	}
	parent, leaf, err := appearanceOpenParent(path, false)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(parent)
	h, err := appearanceNTChild(parent, leaf,
		windows.DELETE|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_OPEN,
		windows.FILE_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := appearanceValidateDirHandle(h); err != nil {
		return err
	}
	if appearanceBeforeAnchoredDirDelete != nil {
		appearanceBeforeAnchoredDirDelete(path)
	}
	return appearanceDeleteHandle(h)
}

// Test hook fired after securing all directory handles, before disposition.
var appearanceBeforeAnchoredDirDelete func(string)

func appearanceIsNotExist(err error) bool {
	return os.IsNotExist(err) || errors.Is(err, windows.STATUS_OBJECT_NAME_NOT_FOUND) || errors.Is(err, windows.STATUS_OBJECT_PATH_NOT_FOUND)
}

func appearanceEnsureDir(path string) error {
	// Open the prospective directory as a child of a fully anchored parent.
	if err := GuardAppearancePath(filepath.Join(path, ".appearance-guard")); err != nil {
		return err
	}
	parent, _, err := appearanceOpenParent(filepath.Join(path, ".appearance-guard"), true)
	if err != nil {
		return err
	}
	windows.CloseHandle(parent)
	return nil
}

func appearanceMkdirTemp(dir, prefix string) (string, error) {
	for i := 0; i < 8; i++ {
		b := [12]byte{}
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		path := filepath.Join(dir, prefix+hex.EncodeToString(b[:]))
		// appearanceOpenParent opens the ancestor via handles.
		parent, leaf, err := appearanceOpenParent(path, true)
		if err != nil {
			return "", err
		}
		h, e := appearanceNTChild(parent, leaf,
			windows.FILE_GENERIC_READ|windows.FILE_GENERIC_WRITE|windows.SYNCHRONIZE,
			windows.FILE_CREATE,
			windows.FILE_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT)
		windows.CloseHandle(parent)
		if e == nil {
			if e = appearanceValidateDirHandle(h); e != nil {
				windows.CloseHandle(h)
				return "", e
			}
			windows.CloseHandle(h)
			return path, nil
		}
	}
	return "", fmt.Errorf("unable to create secure recovery directory")
}

var _ = os.ErrNotExist

// Test hook immediately before handle-relative NT rename.
var appearanceBeforeAnchoredRename func(string)
