//go:build windows

package transport

import (
	"errors"
	"syscall"
)

// isResetError detects TCP resets using the Windows socket error numbers.
func isResetError(err error) bool {
	return errors.Is(err, syscall.WSAECONNRESET) || errors.Is(err, syscall.WSAECONNABORTED) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED)
}
