// Package protocol defines the shared endpoint contract for ASTRA clients.
package protocol

import (
	"errors"
	"net"
	"strconv"
	"strings"
)

var ErrInvalidTarget = errors.New("invalid target")

// Target keeps the original unbracketed host used for authentication.
// Discovery must never replace it with a routing hint.
type Target struct {
	Hostname string
	Port     uint16
}

// Address formats a socket address. Callers still validate DNS and TLS policy.
func (t Target) Address() (string, error) {
	h := t.Hostname
	if t.Port == 0 || h == "" || strings.ContainsAny(h, "/?#@[]\\") ||
		strings.IndexFunc(h, func(r rune) bool { return r <= 32 || r >= 127 }) >= 0 ||
		(strings.Contains(h, ":") && net.ParseIP(h) == nil) {
		return "", ErrInvalidTarget
	}
	return net.JoinHostPort(h, strconv.Itoa(int(t.Port))), nil
}
