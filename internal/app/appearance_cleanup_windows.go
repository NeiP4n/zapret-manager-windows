//go:build windows

package app

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// appearanceRenameRecoverySnapshot moves the already-open source file to
// a random name relative to a held directory handle. Never overwrite other
// recovery material, even in the astronomically unlikely event of a collision.
func appearanceRenameRecoverySnapshot(file, targetDir windows.Handle, name string) error {
	utf16Name, err := windows.UTF16FromString(name)
	if err != nil {
		return err
	}
	n := len(utf16Name) - 1
	var layout appearanceRenameInfo
	offset := int(unsafe.Offsetof(layout.FileName))
	raw := make([]byte, offset+n*2)
	info := (*appearanceRenameInfo)(unsafe.Pointer(&raw[0]))
	info.ReplaceIfExists = 0
	info.RootDirectory = targetDir
	info.FileNameLength = uint32(n * 2)
	copy(unsafe.Slice(&info.FileName[0], n), utf16Name[:n])
	var ios windows.IO_STATUS_BLOCK
	return windows.NtSetInformationFile(file, &ios, &raw[0], uint32(len(raw)), windows.FileRenameInformation)
}

// appearanceStageRecoverySnapshot moves the durable file outside tmp without
// resolving source or destination paths after opening their directory handles.
// A failed open/rename leaves the original source file untouched.
func appearanceStageRecoverySnapshot(dir, store string) (string, bool, error) {
	src := filepath.Join(dir, "snapshot.json")
	if err := GuardAppearancePath(src); err != nil {
		return "", false, err
	}
	sourceDir, leaf, err := appearanceOpenParent(src, false)
	if err != nil {
		return "", false, err
	}
	defer windows.CloseHandle(sourceDir)

	file, err := appearanceNTChild(sourceDir, leaf,
		windows.DELETE|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_OPEN,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT)
	if appearanceIsNotExist(err) {
		return "", false, nil // an incomplete pre-mutation snapshot
	}
	if err != nil {
		return "", false, err
	}
	defer windows.CloseHandle(file)
	var fileInfo windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(file, &fileInfo); err != nil {
		return "", false, err
	}
	if fileInfo.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return "", false, fmt.Errorf("unsafe recovery snapshot: %s", src)
	}

	// Open the escrow directory relative to the volume, without following
	// junctions. Keep both directory handles live across NtSetInformationFile.
	targetDir, _, err := appearanceOpenParent(filepath.Join(store, ".recovery-target"), false)
	if err != nil {
		return "", false, err
	}
	defer windows.CloseHandle(targetDir)
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", false, err
	}
	name := "snapshot-" + hex.EncodeToString(nonce[:]) + ".json"
	if err := appearanceRenameRecoverySnapshot(file, targetDir, name); err != nil {
		return "", false, fmt.Errorf("cannot safely stage recovery snapshot: %w", err)
	}
	return filepath.Join(store, name), true, nil
}

// appearanceCleanupRecoveryPlatform is a two-phase cleanup:
//
//  1. Stage the complete snapshot in an independent recovery store using
//     held native file/directory handles (no path-based copy or rename).
//  2. Delete the original now-empty recovery directory securely.
//  3. Only after confirmed directory deletion, remove the staged snapshot.
//
// A junction swap between phases 1 and 2 can reject the directory deletion,
// but it cannot redirect it or destroy the separately stored snapshot.
// On failure the returned path identifies the surviving recovery file.
// appearanceBeforeRecoveryStage is a deterministic Windows-only test barrier
// before attempting to open a source snapshot. It must not be used by production.
var appearanceBeforeRecoveryStage func(string)

func appearanceCleanupRecoveryPlatform(dir string) (string, error) {
	if filepath.Clean(filepath.Dir(dir)) != filepath.Clean(P("tmp")) {
		return "", fmt.Errorf("unexpected recovery directory: %s", dir)
	}
	store := P("appearance-recovery-preserved")
	if err := appearanceEnsureDir(store); err != nil {
		return "", fmt.Errorf("cannot create recovery store: %w", err)
	}
	if appearanceBeforeRecoveryStage != nil { appearanceBeforeRecoveryStage(dir) }
	staged, present, err := appearanceStageRecoverySnapshot(dir, store)
	if err != nil {
		return "", fmt.Errorf("cannot stage recovery snapshot: %w", err)
	}
	if err := appearanceSecureRemoveDir(dir); err != nil && !appearanceIsNotExist(err) {
		if present {
			return "", fmt.Errorf("cannot remove original recovery directory: %w", err)
		}
		return "", fmt.Errorf("cannot remove empty recovery directory: %w", err)
	}
	if present {
		if err := appearanceSecureRemove(staged); err != nil {
			return "", fmt.Errorf("cannot remove staged recovery snapshot: %w", err)
		}
	}
	return "", nil
}
