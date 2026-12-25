//go:build !windows

package awg

import (
	"fmt"
	"os"
)

// On Unix the private-file API already creates mode 0600 before writing.
// Windows has a separate implementation that supplies an explicit DACL.
type warpACLPolicy struct{}

func captureWarpACL(_ string, _ bool) (*warpACLPolicy, error) { return &warpACLPolicy{}, nil }
func (p *warpACLPolicy) create(dir, pattern string) (*os.File, error) {
	return os.CreateTemp(dir, pattern)
}
func (p *warpACLPolicy) verify(path string, protected bool) error {
	if !protected {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("файл WARP не закрыт от других пользователей")
	}
	return nil
}
