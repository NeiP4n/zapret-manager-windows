//go:build windows

package app

import (
	"os"
	"syscall"
)

func appearanceReparsePoint(path string) (bool, error) {
	ptr, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attr, err := syscall.GetFileAttributes(ptr)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}
