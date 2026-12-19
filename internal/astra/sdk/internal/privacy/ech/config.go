// Package ech constructs fail-closed TLS client configurations for ASTRA.
package ech

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/protocol"
)

// ErrECHRequired indicates that no ECH configuration list was supplied.
var ErrECHRequired = errors.New("ECH configuration list is required")

// NewClientConfig binds certificate verification to the original target hostname.
// A nonempty ECHConfigList is mandatory: crypto/tls rejects malformed lists,
// unsupported configs and rejected ECH handshakes instead of falling back.
// roots is cloned when supplied; nil uses the system trust store.
// The returned config must not be modified after being handed to crypto/tls.
// Callers must propagate handshake errors, never retry without ECH.
func NewClientConfig(target protocol.Target, echConfigList []byte, roots *x509.CertPool) (*tls.Config, error) {
	if _, err := target.Address(); err != nil {
		return nil, err
	}
	if !validDNSName(target.Hostname) {
		return nil, fmt.Errorf("%w: ECH requires a DNS hostname", protocol.ErrInvalidTarget)
	}
	if len(echConfigList) == 0 {
		return nil, ErrECHRequired
	}
	if roots != nil {
		roots = roots.Clone()
	}
	return &tls.Config{
		ServerName:                     target.Hostname,
		MinVersion:                     tls.VersionTLS13,
		MaxVersion:                     tls.VersionTLS13,
		RootCAs:                        roots,
		EncryptedClientHelloConfigList: bytes.Clone(echConfigList),
	}, nil
}

// validDNSName accepts ASCII DNS labels, including already encoded IDNs.
func validDNSName(host string) bool {
	name := strings.TrimSuffix(host, ".")
	if len(name) == 0 || len(name) > 253 || net.ParseIP(name) != nil {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
