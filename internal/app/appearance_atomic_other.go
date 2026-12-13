//go:build !windows

package app

import (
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
