// Package astra binds a single HTTPS exchange to approved endpoints.
// The caller owns authorization, DNS, the overall deadline and response limits.
package astra

import (
	"crypto/x509"
	"net/http"
	"net/netip"
	"time"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/protocol"
	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/transport"
)

// Revision identifies the integration build, independently of Manager.
const Revision = "2026.12.19"
const MaxEndpoints = 8

// Native delegates TLS identity and connection lifetime to the ASTRA SDK.
// Only connection establishment can try another endpoint. GET is never replayed.
func Native(req *http.Request, endpoints []netip.AddrPort, roots *x509.CertPool) (*http.Response, error) {
	if req.Method != http.MethodGet || req.Body != nil || len(endpoints) == 0 || len(endpoints) > MaxEndpoints {
		return nil, transport.ErrHTTPSRequest
	}
	target := protocol.Target{Hostname: req.URL.Hostname(), Port: 443}
	routes := make([]transport.Route, 0, len(endpoints))
	for _, ep := range endpoints {
		route, err := transport.NewRoute(target, ep)
		if err != nil {
			return nil, err
		}
		routes = append(routes, route)
	}
	manager, err := transport.NewConnectionManager(target, roots, transport.ConnectionPolicy{
		AllowedRoutes: routes, MaxAttempts: len(routes), Timeout: 12 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	rt, err := transport.NewManagedRoundTripper(manager, routes)
	if err != nil {
		return nil, err
	}
	return rt.RoundTrip(req)
}
