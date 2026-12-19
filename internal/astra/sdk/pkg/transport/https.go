package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/protocol"
)

var (
	ErrHTTPSAuthority = errors.New("HTTPS authority does not match route")
	ErrHTTPSRoots     = errors.New("HTTPS requires explicit trusted roots")
	ErrHTTPSClosed    = errors.New("HTTPS client closed")
	ErrHTTPSRequest   = errors.New("invalid HTTPS request")
	ErrHTTPSRedirect  = errors.New("invalid HTTPS redirect location")
	ErrHTTPSUpgrade   = errors.New("HTTPS protocol upgrade is not supported")
)

// HTTPSClient is a direct HTTP/1.1 client bound to one Route. It is safe for
// concurrent use and must not be copied. Use NewHTTPSClient or
// NewECHHTTPSClient to construct it.
type HTTPSClient struct {
	authority        string
	defaultAuthority string
	transport        *http.Transport
	lifetime         context.Context
	cancel           context.CancelFunc
	padRequest       bool
}

// NewHTTPSClient copies the supplied roots and binds TLS and HTTP identity to
// the original Target. It does not resolve names or contact the network.
// The caller must authorize the selected endpoint before construction.
func NewHTTPSClient(route Route, roots *x509.CertPool) (*HTTPSClient, error) {
	if err := route.Validate(); err != nil {
		return nil, err
	}
	target := route.Target()
	if !ValidHTTPSName(target.Hostname) {
		return nil, protocol.ErrInvalidTarget
	}
	if roots == nil {
		return nil, ErrHTTPSRoots
	}
	return newHTTPSClient(route, &tls.Config{ServerName: target.Hostname, RootCAs: roots.Clone(), MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13})
}

// newHTTPSClient takes ownership of a private, already validated TLS config.
func newHTTPSClient(route Route, config *tls.Config) (*HTTPSClient, error) {
	target := route.Target()
	authority, err := target.Address()
	if err != nil {
		return nil, err
	}
	c := &HTTPSClient{authority: authority}
	if target.Port == 443 {
		c.defaultAuthority = strings.TrimSuffix(authority, ":443")
	}
	c.lifetime, c.cancel = context.WithCancel(context.Background())
	// The SDK and managed connections share the same HTTP/1.1-only policy.
	// TLS rejects incompatible ALPN selections before any HTTP request.
	config.NextProtos = []string{"http/1.1"}
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	c.transport = &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !c.matchesAuthority(addr) || network != "tcp" {
				return nil, ErrHTTPSAuthority
			}
			return dialer.DialContext(ctx, "tcp", route.Endpoint().String())
		},
		TLSClientConfig:     config,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     30 * time.Second,
		MaxIdleConnsPerHost: 2,
	}
	return c, nil
}

// ValidHTTPSName checks the SDK's DNS label and literal IP syntax. It does
// not resolve a name, authorize a route or authenticate a service.
func ValidHTTPSName(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == ""
	}
	name := strings.TrimSuffix(host, ".")
	if len(name) == 0 || len(name) > 253 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}

func (c *HTTPSClient) matchesAuthority(s string) bool {
	return equalASCIIFold(s, c.authority) || c.defaultAuthority != "" && equalASCIIFold(s, c.defaultAuthority)
}

// equalASCIIFold permits only ASCII case differences. In particular, Unicode
// characters with ASCII case-fold equivalents are not service identities.
func equalASCIIFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	lower := func(c byte) byte {
		if c >= 'A' && c <= 'Z' {
			return c + ('a' - 'A')
		}
		return c
	}
	for i := 0; i < len(a); i++ {
		if a[i] >= 128 || b[i] >= 128 || lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

func (c *HTTPSClient) checkRequest(req *http.Request) error {
	if req == nil || req.URL == nil || req.URL.Opaque != "" || req.RequestURI != "" || req.Method == http.MethodConnect {
		return ErrHTTPSRequest
	}
	if req.URL.Scheme != "https" || req.URL.User != nil || !c.matchesAuthority(req.URL.Host) || req.Host != "" && !c.matchesAuthority(req.Host) {
		return ErrHTTPSAuthority
	}
	return nil
}

// checkRedirect validates only the redirect statuses recognized by net/http.
// Never propagate URL parsing errors: their messages can contain Location
// verbatim, including secrets. Do not follow even valid redirects.
func (c *HTTPSClient) checkRedirect(req *http.Request, resp *http.Response) error {
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
	default:
		return nil
	}
	locations := resp.Header.Values("Location")
	if len(locations) == 0 || len(locations) == 1 && locations[0] == "" {
		return nil
	}
	if len(locations) != 1 {
		return ErrHTTPSRedirect
	}
	destination, err := req.URL.Parse(locations[0])
	if err != nil {
		return ErrHTTPSRedirect
	}
	if destination.Opaque != "" || destination.Scheme != "https" || destination.User != nil || !c.matchesAuthority(destination.Host) {
		return ErrHTTPSAuthority
	}
	return nil
}

// Do sends one HTTPS request. Same-authority redirects are returned as 3xx;
// malformed or cross-authority redirects are errors. The caller must close
// the response body and supply a request context with an appropriate deadline
// for the whole exchange.
func (c *HTTPSClient) Do(req *http.Request) (*http.Response, error) {
	reject := func(err error) (*http.Response, error) {
		if req != nil && req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, &RoundTripError{Err: err}
	}
	if c == nil || c.transport == nil || c.lifetime.Err() != nil {
		return reject(ErrHTTPSClosed)
	}
	if err := c.checkRequest(req); err != nil {
		return reject(err)
	}
	ctx, cancel := context.WithCancel(req.Context())
	stop := context.AfterFunc(c.lifetime, cancel)
	release := func() { stop(); cancel() }
	if c.lifetime.Err() != nil {
		release()
		return reject(ErrHTTPSClosed)
	}
	// Use one RoundTrip rather than http.Client.Do, which parses Location
	// before CheckRedirect and can embed a malformed URL in its error.
	request := req.Clone(ctx)
	if request.Header == nil {
		request.Header = make(http.Header)
	}
	if c.padRequest {
		if err := padRequestToBucket(request); err != nil {
			release()
			return reject(err)
		}
	}
	resp, err := c.transport.RoundTrip(request)
	if err != nil {
		// Prefer cancellation observed at the caller boundary to a transport
		// error caused by the connection being closed concurrently.
		if canceled := req.Context().Err(); canceled != nil {
			err = canceled
		} else if canceled := c.lifetime.Err(); canceled != nil {
			err = canceled
		}
		release()
		return nil, &RoundTripError{Err: classifyHTTPSError(err)}
	}
	if resp.StatusCode == http.StatusSwitchingProtocols {
		// An upgraded connection leaves Transport's ordinary cancellation
		// and idle-connection lifecycle. Never expose it to the caller.
		release()
		_ = resp.Body.Close()
		return nil, &RoundTripError{Err: ErrHTTPSUpgrade}
	}
	if err := c.checkRedirect(req, resp); err != nil {
		// Cancel before closing the body so a rejected redirect cannot keep
		// the request alive. Never read or drain its untrusted body here.
		release()
		_ = resp.Body.Close()
		return nil, &RoundTripError{Err: err}
	}
	resp.Body = &httpsBody{ReadCloser: resp.Body, release: release, requestContext: req.Context(), lifetime: c.lifetime}
	return resp, nil
}

// Close cancels outstanding requests and closes idle connections. It is
// idempotent; no subsequent request is accepted. Callers still close bodies.
func (c *HTTPSClient) Close() error {
	if c != nil && c.cancel != nil {
		c.cancel()
		c.transport.CloseIdleConnections()
	}
	return nil
}

type httpsBody struct {
	io.ReadCloser
	once           sync.Once
	release        func()
	requestContext context.Context
	lifetime       context.Context
	readErr        error // owned by the reader; Close does not access it
}

func (b *httpsBody) canceled() error {
	if err := b.requestContext.Err(); err != nil {
		return err
	}
	return b.lifetime.Err()
}

func (b *httpsBody) Read(p []byte) (int, error) {
	if b.readErr != nil {
		return 0, b.readErr
	}
	if err := b.canceled(); err != nil {
		b.readErr = err
		b.once.Do(b.release)
		return 0, err
	}
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		// A peer may finish the body as cancellation closes the connection.
		// Preserve an observed caller cancellation rather than reporting EOF.
		if canceled := b.canceled(); canceled != nil {
			err = canceled
		}
		err = classifyHTTPSError(err)
		b.readErr = err
		b.once.Do(b.release)
	}
	return n, err
}

func (b *httpsBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.release)
	return classifyHTTPSError(err)
}
