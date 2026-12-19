//go:build !windows

package transport

import (
	"errors"
	"syscall"
)

// isResetError detects TCP resets on non-Windows platforms.
func isResetError(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED)
}
