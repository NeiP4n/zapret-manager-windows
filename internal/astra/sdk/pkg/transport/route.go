package transport

import (
	"errors"
	"net/netip"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/protocol"
)

// ErrInvalidRoute indicates an unusable socket endpoint.
var ErrInvalidRoute = errors.New("invalid route endpoint")

// Route binds the original service target to a separately selected IP endpoint.
// Its fields are private and copied by value; the zero value is invalid.
// A route conveys neither authorization to connect nor proof of peer identity.
type Route struct {
	target   protocol.Target
	endpoint netip.AddrPort
}

// NewRoute records a selection made by the caller, without DNS or network I/O.
// The socket port may differ from the original service port. The target is
// retained verbatim; neither an alias nor an address hint replaces its name.
func NewRoute(target protocol.Target, endpoint netip.AddrPort) (Route, error) {
	r := Route{target: target, endpoint: endpoint}
	if err := r.Validate(); err != nil {
		return Route{}, err
	}
	return r, nil
}

// Validate checks structure only. Consumers must independently enforce the
// destination policy, TLS identity, and application protocol requirements.
func (r Route) Validate() error {
	if _, err := r.target.Address(); err != nil {
		return err
	}
	ip := r.endpoint.Addr()
	if !ip.IsValid() || r.endpoint.Port() == 0 || ip.Zone() != "" || ip.Is4In6() ||
		!(ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		return ErrInvalidRoute
	}
	return nil
}

// Target returns the original service identity and authority, not a DNS alias.
func (r Route) Target() protocol.Target { return r.target }

// Endpoint returns the socket destination, not a TLS name or HTTP authority.
func (r Route) Endpoint() netip.AddrPort { return r.endpoint }
