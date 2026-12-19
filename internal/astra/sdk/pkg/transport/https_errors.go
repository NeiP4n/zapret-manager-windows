package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
)

// HTTPS error categories contain no request, response, certificate or socket
// details. Use errors.Is rather than matching strings or extracting raw errors.
var (
	ErrHTTPSTransport        = errors.New("HTTPS transport failure")
	ErrHTTPSTimeout          = errors.New("HTTPS transport timeout")
	ErrHTTPSTLS              = errors.New("HTTPS TLS failure")
	ErrHTTPSCertificate      = fmt.Errorf("%w: certificate verification failed", ErrHTTPSTLS)
	ErrHTTPSHostname         = fmt.Errorf("%w: hostname mismatch", ErrHTTPSCertificate)
	ErrHTTPSUnknownAuthority = fmt.Errorf("%w: untrusted certificate authority", ErrHTTPSCertificate)
	ErrHTTPSECHRequired      = fmt.Errorf("%w: ECH configuration required", ErrHTTPSTLS)
	ErrHTTPSECHRejected      = fmt.Errorf("%w: ECH rejected", ErrHTTPSTLS)
)

// classifyHTTPSError deliberately discards the original error, including its
// unwrap chain. Both peer-controlled and caller-controlled strings may appear
// in net/http, TLS, net and body errors. Never format or retain those errors.
func classifyHTTPSError(err error) error {
	if err == nil {
		return nil
	}
	for _, safe := range []error{
		context.Canceled, context.DeadlineExceeded, ErrHTTPSAuthority, ErrHTTPSECHRejected,
		ErrClientHelloPolicy,
		io.EOF, io.ErrUnexpectedEOF,
	} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	var rejection *tls.ECHRejectionError
	if errors.As(err, &rejection) {
		return ErrHTTPSECHRejected
	}
	var name x509.HostnameError
	if errors.As(err, &name) {
		return ErrHTTPSHostname
	}
	var authority x509.UnknownAuthorityError
	if errors.As(err, &authority) {
		return ErrHTTPSUnknownAuthority
	}
	var invalid x509.CertificateInvalidError
	var verification *tls.CertificateVerificationError
	if errors.As(err, &invalid) || errors.As(err, &verification) {
		return ErrHTTPSCertificate
	}
	var record tls.RecordHeaderError
	var alert tls.AlertError
	if errors.As(err, &record) || errors.As(err, &alert) {
		return ErrHTTPSTLS
	}
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		return ErrHTTPSTimeout
	}
	return ErrHTTPSTransport
}
