package transport

import "errors"

// DialError reports a failure establishing a stream. Err must be non-nil.
type DialError struct {
	Err error
}

func (e *DialError) Error() string {
	return "transport dial: " + e.Err.Error()
}

func (e *DialError) Unwrap() error { return e.Err }

// Permanent reports identity failures that another GET must not retry.
func (e *DialError) Permanent() bool {
	return errors.Is(e.Err, ErrHTTPSCertificate) || errors.Is(e.Err, ErrHTTPSECHRequired) ||
		errors.Is(e.Err, ErrClientHelloPolicy) || routeAuthenticationFailure(e.Err)
}

// RoundTripError reports an HTTP transaction failure, not an HTTP error status.
// Err must be non-nil.
type RoundTripError struct {
	Err error
}

func (e *RoundTripError) Error() string {
	return "transport round trip: " + e.Err.Error()
}

func (e *RoundTripError) Unwrap() error { return e.Err }
