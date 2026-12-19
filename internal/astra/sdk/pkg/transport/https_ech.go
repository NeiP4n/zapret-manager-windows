package transport

import (
	"crypto/tls"
	"crypto/x509"
	"errors"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/internal/privacy/ech"
)

// NewECHHTTPSClient constructs a route-bound HTTPS client requiring ECH.
// It performs no network I/O, copies roots and echConfigList, and retains
// the original Target for TLS and HTTP identity. The caller must authorize
// the selected endpoint. Nonempty malformed or unsupported ECH lists fail
// during the TLS handshake. Neither rejection nor other errors cause a
// retry without ECH; retry configurations are not exposed or applied.
func NewECHHTTPSClient(route Route, echConfigList []byte, roots *x509.CertPool) (*HTTPSClient, error) {
	if err := route.Validate(); err != nil {
		return nil, err
	}
	if roots == nil {
		return nil, ErrHTTPSRoots
	}
	config, err := ech.NewClientConfig(route.Target(), echConfigList, roots)
	if errors.Is(err, ech.ErrECHRequired) {
		return nil, ErrHTTPSECHRequired
	}
	if err != nil {
		return nil, err
	}
	// crypto/tls already fails the handshake on ECH rejection. Also require
	// accepted ECH before a successful connection can carry any HTTP data.
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if !state.ECHAccepted {
			return ErrHTTPSECHRejected
		}
		return nil
	}
	return newHTTPSClient(route, config)
}
