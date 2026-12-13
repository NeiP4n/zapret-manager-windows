//go:build windows

package app

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// appearancePublishVerifiedRecovery creates an independent durable snapshot
// from the immutable pre-mutation bytes. Neither a junctioned tmp directory
// nor a replaced first escrow parent is consulted for its contents or path.
// A RecoveryPath is returned ONLY after reading back identical bytes through
// Windows no-reparse, handle-relative opens.
func appearancePublishVerifiedRecovery(snapshotBytes []byte) (string, error) {
	if len(snapshotBytes) == 0 {
		return "", fmt.Errorf("пустые данные аварийного снимка")
	}
	store := P("appearance-recovery-failsafe")
	if err := appearanceEnsureDir(store); err != nil {
		return "", fmt.Errorf("создание защищённого recovery-хранилища: %w", err)
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	target := filepath.Join(store, "snapshot-"+hex.EncodeToString(nonce[:])+".json")
	if err := atomicAppearanceWrite(target, snapshotBytes, 0600); err != nil {
		return "", fmt.Errorf("запись защищённого снимка: %w", err)
	}
	if err := appearanceVerifyRecoveryBytes(target, snapshotBytes); err != nil {
		return "", fmt.Errorf("аварийный снимок записан, но чтение не подтверждено: %w", err)
	}
	return target, nil
}

func appearanceVerifyRecoveryBytes(path string, expected []byte) error {
	if err := GuardAppearancePath(path); err != nil {
		return err
	}
	parent, leaf, err := appearanceOpenParent(path, false)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(parent)
	file, err := appearanceNTChild(parent, leaf,
		windows.FILE_GENERIC_READ|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_OPEN,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_OPEN_REPARSE_POINT|windows.FILE_SYNCHRONOUS_IO_NONALERT)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(file)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(file, &info); err != nil {
		return err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		return fmt.Errorf("аварийный файл — reparse point или каталог: %s", path)
	}
	if size := (uint64(info.FileSizeHigh) << 32) | uint64(info.FileSizeLow); size != uint64(len(expected)) {
		return fmt.Errorf("размер аварийного снимка %d не совпадает с исходным %d", size, len(expected))
	}
	var block [32 << 10]byte
	for offset := 0; offset < len(expected); {
		size := len(block)
		if size > len(expected)-offset {
			size = len(expected)-offset
		}
		var n uint32
		if err := windows.ReadFile(file, block[:size], &n, nil); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("неполное чтение аварийного снимка")
		}
		for i := 0; i < int(n); i++ {
			if block[i] != expected[offset+i] {
				return fmt.Errorf("повреждены байты аварийного снимка на смещении %d", offset+i)
			}
		}
		offset += int(n)
	}
	return nil
}
