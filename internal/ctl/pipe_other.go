//go:build !windows

package ctl

import "errors"

// The control pipe is a Windows named pipe; elsewhere the tray does
// not exist and the channel is simply unavailable (dev builds).
func Serve() {}

func Call(Request) (Response, error) {
	return Response{}, errors.New("канал управления доступен только в Windows")
}
