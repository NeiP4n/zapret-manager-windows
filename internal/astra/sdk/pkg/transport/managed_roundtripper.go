package transport

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// ManagedRoundTripper implements http.RoundTripper using one independently
// established ManagedHTTPSClient per request. It is safe for concurrent use.
// It neither pools connections nor retries HTTP requests. The request context
// governs establishment and the exchange; callers must close response bodies.
// http.Client redirect handling is a separate caller policy.
type ManagedRoundTripper struct {
	manager  *ConnectionManager
	adaptive *AdaptiveConnector // nil for the original ordered adapter
	routes   []Route
	guard    *HTTPSClient // identity-only request checker; owns no transport
}

var _ http.RoundTripper = (*ManagedRoundTripper)(nil)

// NewManagedRoundTripper copies an explicit, distinct, ordered sequence of
// routes authorized by manager. Construction performs no network I/O. The
// manager must remain immutable and inputs must not be mutated concurrently
// during construction. Routes beyond the attempt cap are also validated.
func NewManagedRoundTripper(manager *ConnectionManager, routes []Route) (*ManagedRoundTripper, error) {
	if manager == nil || manager.config == nil || len(routes) == 0 || len(routes) > maxManagedRoutes {
		return nil, ErrConnectionPolicy
	}
	sequence := slices.Clone(routes)
	seen := make(map[Route]struct{}, len(sequence))
	for _, route := range sequence {
		if _, ok := manager.allowed[route]; !ok {
			return nil, ErrRouteDenied
		}
		if _, duplicate := seen[route]; duplicate {
			return nil, ErrConnectionPolicy
		}
		seen[route] = struct{}{}
	}
	target := sequence[0].Target()
	authority, err := target.Address()
	if err != nil {
		return nil, err
	}
	guard := &HTTPSClient{authority: authority}
	if target.Port == 443 {
		guard.defaultAuthority = strings.TrimSuffix(authority, ":443")
	}
	return &ManagedRoundTripper{manager: manager, routes: sequence, guard: guard}, nil
}

// NewAdaptiveManagedRoundTripper opts into the supplied connector's existing
// authenticated establishment history. It uses the same immutable manager
// and validates and copies the entire authorized route list before any I/O.
// The connector may be shared across adapters; its history, TTL and limits
// are not reset or changed. As with NewManagedRoundTripper, callers must not
// mutate routes concurrently with construction. No HTTP retry is added.
func NewAdaptiveManagedRoundTripper(connector *AdaptiveConnector, routes []Route) (*ManagedRoundTripper, error) {
	if connector == nil || connector.manager == nil {
		return nil, ErrConnectionPolicy
	}
	rt, err := NewManagedRoundTripper(connector.manager, routes)
	if err != nil {
		return nil, err
	}
	rt.adaptive = connector
	return rt, nil
}

// RoundTrip validates the SDK request shape and authority, method and header
// syntax before dialing. It makes one establishment call (ConnectOrdered by
// default, AdaptiveConnector.Connect when opted in) and at most one Do call.
// The manager's TCP attempt/deadline limits and TLS/ECH policy still
// apply. Establishment errors retain their safe DialError categories; HTTP
// errors retain the SDK's safe RoundTripError categories. As with net/http,
// the caller must not mutate a request while its exchange is in progress.
func (t *ManagedRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	reject := func(err error) (*http.Response, error) {
		if req != nil && req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, &RoundTripError{Err: err}
	}
	if t == nil || t.manager == nil || t.guard == nil {
		return reject(ErrConnectionPolicy)
	}
	if err := t.guard.checkRequest(req); err != nil {
		return reject(err)
	}
	if req.Method != "" && !managedHTTPToken(req.Method) || !managedHTTPHeaders(req.Header) || !managedHTTPHeaders(req.Trailer) {
		return reject(ErrHTTPSRequest)
	}
	if err := req.Context().Err(); err != nil {
		return reject(err)
	}
	connect := t.manager.ConnectOrdered
	if t.adaptive != nil {
		connect = t.adaptive.Connect
	}
	client, err := connect(req.Context(), t.routes)
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	// net/http may close a request body asynchronously on failure. Share a
	// once-guard with the SDK so an explicit error cleanup cannot close the
	// caller's body twice. Preserve the special http.NoBody sentinel.
	request := req.Clone(req.Context())
	if request.Body != nil && request.Body != http.NoBody {
		request.Body = &managedRequestBody{ReadCloser: request.Body}
	}
	resp, err := client.Do(request)
	if err != nil {
		_ = client.Close()
		if request.Body != nil {
			_ = request.Body.Close()
		}
		return nil, err
	}
	resp.Body = &managedResponseBody{ReadCloser: resp.Body, client: client}
	return resp, nil
}

// Validate token syntax without adding a dependency. Empty method means GET
// in net/http; header names must always be nonempty tokens.
func managedHTTPToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c))) {
			return false
		}
	}
	return true
}

func managedHTTPHeaders(headers http.Header) bool {
	for name, values := range headers {
		if !managedHTTPToken(name) {
			return false
		}
		for _, value := range values {
			for i := 0; i < len(value); i++ {
				if value[i] < 32 && value[i] != '\t' || value[i] == 127 {
					return false
				}
			}
		}
	}
	return true
}

type managedRequestBody struct {
	io.ReadCloser
	once sync.Once
	err  error
}

func (b *managedRequestBody) Close() error {
	b.once.Do(func() { b.err = b.ReadCloser.Close() })
	return b.err
}

// A response owns its one-shot client. Close is idempotent and can interrupt
// a pending Read; concurrent Reads themselves are not supported. A non-EOF
// read error also releases the client. EOF still requires the caller to Close.
type managedResponseBody struct {
	io.ReadCloser
	client *ManagedHTTPSClient
	once   sync.Once
	err    error
}

func (b *managedResponseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		_ = b.Close()
	}
	return n, err
}

func (b *managedResponseBody) Close() error {
	b.once.Do(func() {
		// Close the socket first so cleanup cannot wait for an unfinished body.
		b.err = errors.Join(b.client.Close(), b.ReadCloser.Close())
	})
	return b.err
}
