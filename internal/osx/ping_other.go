//go:build !windows

package osx

import (
	"context"
	"fmt"
)

func PingIPv4(context.Context, string) (int, error) {
	return 0, fmt.Errorf("ICMP доступен в Windows")
}

func PingHost(context.Context, string) (int, error) {
	return 0, fmt.Errorf("ICMP доступен в Windows")
}
