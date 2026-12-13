//go:build !windows

package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func atomicAppearanceWrite(path string, data []byte, mode fs.FileMode) error {
	if err := GuardAppearancePath(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if err := GuardAppearancePath(path); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".appearance-*.zmtmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	err = f.Chmod(mode.Perm())
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := GuardAppearancePath(path); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func appearanceSecureRemoveDir(path string) error {
	if err := GuardAppearancePath(path); err != nil {
		return err
	}
	return os.Remove(path)
}
func appearanceIsNotExist(err error) bool { return os.IsNotExist(err) }

func appearanceSecureRemove(path string) error               { return os.Remove(path) }
func appearanceEnsureDir(path string) error                  { return os.MkdirAll(path, 0700) }
func appearanceMkdirTemp(dir, prefix string) (string, error) { return os.MkdirTemp(dir, prefix) }

// Non-Windows dev-mode cleanup also preserves a separately located snapshot
// until its source recovery directory has been deleted successfully.
func appearanceCleanupRecoveryPlatform(dir string) (string, error) {
	store := P("appearance-recovery-preserved")
	if err := appearanceEnsureDir(store); err != nil {
		return dir, fmt.Errorf("create recovery escrow: %w", err)
	}

	src := filepath.Join(dir, "snapshot.json")
	staged := ""
	fi, err := os.Lstat(src)
	if err != nil {
		if !os.IsNotExist(err) {
			return dir, err
		}
	} else {
		if !fi.Mode().IsRegular() {
			return dir, fmt.Errorf("unsafe recovery snapshot: %s", src)
		}
		if err := GuardAppearancePath(src); err != nil {
			return dir, err
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return dir, err
		}
		staged = filepath.Join(store, "snapshot-"+hex.EncodeToString(nonce[:])+".json")
		if err := GuardAppearancePath(staged); err != nil {
			return dir, err
		}
		if err := os.Rename(src, staged); err != nil {
			return dir, err
		}
	}

	if err := appearanceSecureRemoveDir(dir); err != nil && !appearanceIsNotExist(err) {
		if staged != "" {
			return staged, fmt.Errorf("remove recovery directory: %w", err)
		}
		return dir, fmt.Errorf("remove empty recovery directory: %w", err)
	}
	if staged != "" {
		if err := appearanceSecureRemove(staged); err != nil {
			return staged, fmt.Errorf("remove saved recovery snapshot: %w", err)
		}
	}
	return "", nil
}

// appearancePublishVerifiedRecovery writes the immutable snapshot to a
// separate fail-safe directory rather than relying on a possibly renamed tmp
// or escrow path. Linux dev-mode checks the resulting bytes before returning.
func appearancePublishVerifiedRecovery(snapshotBytes []byte) (string, error) {
	if len(snapshotBytes) == 0 { return "", fmt.Errorf("empty recovery snapshot") }
	store := P("appearance-recovery-failsafe")
	if err := appearanceEnsureDir(store); err != nil { return "", err }
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil { return "", err }
	dest := filepath.Join(store, "snapshot-"+hex.EncodeToString(nonce[:])+".json")
	if err := atomicAppearanceWrite(dest, snapshotBytes, 0600); err != nil { return "", err }
	if err := GuardAppearancePath(dest); err != nil { return "", err }
	realBytes, err := os.ReadFile(dest)
	if err != nil { return "", err }
	if !bytes.Equal(realBytes, snapshotBytes) { return "", fmt.Errorf("recovery bytes mismatch") }
	return dest, nil
}
