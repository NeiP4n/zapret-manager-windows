// Package transport separates stream connections from HTTP exchanges.
package transport

import (
	"context"
	"net"
	"net/http"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/protocol"
)

// Dialer establishes a stream to the original target. The context controls
// establishment, not the lifetime of a successfully returned connection.
// Implementations must honor cancellation and deadlines, return a non-nil
// connection only on success, and preserve the cause of failures.
type Dialer interface {
	DialContext(ctx context.Context, target protocol.Target) (net.Conn, error)
}

// RoundTripper performs a single HTTP transaction using the request context.
// It follows the standard net/http.RoundTripper contract, including concurrent
// use, response body ownership and cancellation while reading the body.
type RoundTripper interface {
	http.RoundTripper
}
