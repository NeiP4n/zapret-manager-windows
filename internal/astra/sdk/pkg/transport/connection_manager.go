package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/protocol"
)

var (
	ErrConnectionPolicy   = errors.New("invalid connection policy")
	ErrRouteDenied        = errors.New("route not authorized by connection policy")
	ErrConnectionAttempts = errors.New("connection attempt limit reached")
	ErrManagedHTTPSUsed   = errors.New("managed HTTPS connection already used")
)

const (
	maxManagedRoutes   = 16
	maxManagedAttempts = 8
	maxManagedTimeout  = 30 * time.Second
	managedRetryPause  = 10 * time.Millisecond

	// echFallbackMinBudget is the minimum time that must remain on the caller's
	// deadline before a handshake-timeout retry is allowed. With less budget the
	// plain retry cannot finish and is skipped.
	echFallbackMinBudget = 250 * time.Millisecond
	// echAlertRequired is the RFC 9849 TLS alert_ech_required alert (121).
	echAlertRequired = 121
)

// ConnectionPolicy is an explicit, immutable-at-construction authorization
// snapshot for one service. Attempts are sequential TCP connection attempts
// to caller-selected routes, not HTTP retries. A non-nil ECHConfigList or
// RequireECH selects strict ECH for every connection. Only the guarded
// constructor recognizes the explicit legacy exception below.
type ConnectionPolicy struct {
	AllowedRoutes []Route
	MaxAttempts   int
	Timeout       time.Duration
	RequireECH    bool
	ECHConfigList []byte
	// AllowECHFallback explicitly permits disclosure of the target name
	// on a legacy retry. It is incompatible with RequireECH. Default false.
	AllowECHFallback bool
}

// ConnectionManager establishes TLS connections only to explicitly authorized
// routes. It owns no sockets between establishment calls and is safe for concurrent
// use. The caller must Close every returned managed client.
type ConnectionManager struct {
	allowed     map[Route]struct{}
	config      *tls.Config
	maxAttempts int
	timeout     time.Duration
	dial        func(context.Context, string, string) (net.Conn, error)
	echFallback *echFallback
	padRequest  bool
}

// echFallback is absent for strict connections.
type echFallback struct {
	config *tls.Config
	dial   func(context.Context, string, string) (net.Conn, error)
}

// NewConnectionManager performs no network I/O. It validates one original
// target and copies the authorization and TLS configuration. The caller must
// authorize each endpoint; structural Route validation is not authorization.
func NewConnectionManager(target protocol.Target, roots *x509.CertPool, policy ConnectionPolicy) (*ConnectionManager, error) {
	if policy.RequireECH && policy.AllowECHFallback {
		return nil, ErrConnectionPolicy
	}
	if len(policy.AllowedRoutes) == 0 || len(policy.AllowedRoutes) > maxManagedRoutes ||
		policy.MaxAttempts <= 0 || policy.MaxAttempts > maxManagedAttempts ||
		policy.Timeout <= 0 || policy.Timeout > maxManagedTimeout {
		return nil, ErrConnectionPolicy
	}
	allowed := make(map[Route]struct{}, len(policy.AllowedRoutes))
	for _, route := range policy.AllowedRoutes {
		if route.Validate() != nil || route.Target() != target {
			return nil, ErrRouteDenied
		}
		allowed[route] = struct{}{}
	}
	// Reuse the public SDK constructors' identity, roots and ECH validation.
	// The temporary SDK has not dialed and its private config is immutable.
	var sdk *HTTPSClient
	var err error
	if policy.RequireECH || policy.ECHConfigList != nil {
		sdk, err = NewECHHTTPSClient(policy.AllowedRoutes[0], policy.ECHConfigList, roots)
	} else {
		sdk, err = NewHTTPSClient(policy.AllowedRoutes[0], roots)
	}
	if err != nil {
		return nil, err
	}
	defer sdk.Close()
	return &ConnectionManager{allowed: allowed, config: sdk.transport.TLSClientConfig.Clone(), maxAttempts: policy.MaxAttempts, timeout: policy.Timeout, dial: (&net.Dialer{}).DialContext}, nil
}

// Connect establishes one authenticated connection under a single deadline.
// Only failures before TCP establishment can be retried, on the same route;
// any TLS failure is terminal. No HTTP request has been sent at this point.
// The context governs establishment only. Do needs its own request context.
func (m *ConnectionManager) Connect(parent context.Context, route Route) (*ManagedHTTPSClient, error) {
	return m.connect(parent, []Route{route}, true)
}

// ConnectOrdered attempts the caller's exact route sequence once, stopping
// at the shared attempt limit or deadline. Only a failed TCP dial permits
// advancing to the next route. The entire sequence must be authorized before
// dialing; duplicates are rejected. Do not mutate routes during this call.
// Each TCP attempt has a smaller deadline within the shared budget.
// TLS and ECH failures are terminal, and no HTTP request is sent here.
func (m *ConnectionManager) ConnectOrdered(parent context.Context, routes []Route) (*ManagedHTTPSClient, error) {
	return m.connect(parent, routes, false)
}

// orderedAttemptDeadline leaves one share of the remaining budget for TLS
// and divides the rest among the remaining eligible TCP attempts.
func orderedAttemptDeadline(now, overall time.Time, attemptsLeft int) time.Time {
	return now.Add(overall.Sub(now) / time.Duration(attemptsLeft+1))
}

func (m *ConnectionManager) connect(parent context.Context, routes []Route, repeat bool) (*ManagedHTTPSClient, error) {
	return m.connectObserved(parent, routes, repeat, nil)
}

// copyConnectionSequence validates the entire sequence, including routes past
// the attempt cap. It never consults history or performs network I/O.
func (m *ConnectionManager) copyConnectionSequence(routes []Route) ([]Route, error) {
	if m == nil || m.config == nil || len(routes) == 0 || len(routes) > maxManagedRoutes {
		return nil, ErrConnectionPolicy
	}
	sequence := slices.Clone(routes)
	seen := make(map[Route]struct{}, len(sequence))
	for _, route := range sequence {
		if _, ok := m.allowed[route]; !ok {
			return nil, ErrRouteDenied
		}
		if _, duplicate := seen[route]; duplicate {
			return nil, ErrConnectionPolicy
		}
		seen[route] = struct{}{}
	}
	return sequence, nil
}

// observeOutcome receives eligible establishment outcomes, never HTTP results.
// It checks cancellation before committing a sample and must not perform I/O.
func (m *ConnectionManager) connectObserved(parent context.Context, routes []Route, repeat bool, observeOutcome func(context.Context, Route, bool) error) (*ManagedHTTPSClient, error) {
	if parent == nil {
		return nil, &DialError{Err: ErrConnectionPolicy}
	}
	sequence, err := m.copyConnectionSequence(routes)
	if err != nil {
		return nil, &DialError{Err: err}
	}
	ctx, cancel := context.WithTimeout(parent, m.timeout)
	defer cancel()
	return m.connectWithinBudgetWithParent(parent, ctx, sequence, repeat, observeOutcome)
}

// establishmentContextErr treats an elapsed absolute deadline as terminal
// even while the runtime has not yet published context cancellation.
// An already observed cancellation keeps its original error category.
func establishmentContextErr(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return nil
}

// connectWithinBudget keeps the original test-facing signature; the caller's
// context is both the parent and the establishment context.
func (m *ConnectionManager) connectWithinBudget(ctx context.Context, sequence []Route, repeat bool, observeOutcome func(context.Context, Route, bool) error) (*ManagedHTTPSClient, error) {
	return m.connectWithinBudgetWithParent(ctx, ctx, sequence, repeat, observeOutcome)
}

// connectWithinBudgetWithParent receives an already validated sequence, the
// caller's parent context and the shared establishment context. The parent is
// needed to distinguish a caller cancellation from the manager's own timeout
// when deciding whether the single ECH fallback retry is allowed.
func (m *ConnectionManager) connectWithinBudgetWithParent(parent, ctx context.Context, sequence []Route, repeat bool, observeOutcome func(context.Context, Route, bool) error) (*ManagedHTTPSClient, error) {
	attempts := m.maxAttempts
	if !repeat {
		attempts = min(attempts, len(sequence))
	}
	fallbackUsed := false
	for attempt := 0; attempt < attempts; attempt++ {
		route := sequence[0]
		if !repeat {
			route = sequence[attempt]
		}
		if err := establishmentContextErr(ctx); err != nil {
			return nil, &DialError{Err: err}
		}
		dialCtx := ctx
		stopDial := func() {}
		if !repeat {
			overall, _ := ctx.Deadline()
			dialCtx, stopDial = context.WithDeadline(ctx, orderedAttemptDeadline(time.Now(), overall, attempts-attempt))
		}
		raw, err := m.dial(dialCtx, "tcp", route.Endpoint().String())
		// Inspect the child before canceling it. A dial may report its deadline
		// before the child context records expiry. In ordered mode either
		// signal is a local timeout unless the overall context has expired.
		localTimeout := !repeat && (errors.Is(dialCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded))
		stopDial()
		if localTimeout {
			err = context.DeadlineExceeded
		}
		if err != nil && raw != nil {
			_ = raw.Close()
			raw = nil
		}
		// The overall deadline wins over a local attempt timeout, including
		// when both timers have reached the same absolute deadline but Err
		// has not been published yet. Do not record either kind of TCP
		// outcome or hand a late socket to TLS in this case.
		if canceled := establishmentContextErr(ctx); canceled != nil {
			if raw != nil {
				_ = raw.Close()
			}
			return nil, &DialError{Err: canceled}
		}
		if err != nil {
			if !localTimeout && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				return nil, &DialError{Err: classifyHTTPSError(err)}
			}
			if observeOutcome != nil {
				if err := observeOutcome(ctx, route, false); err != nil {
					return nil, &DialError{Err: err}
				}
			}
			if attempt+1 == attempts {
				cause := classifyHTTPSError(err)
				if localTimeout {
					cause = ErrHTTPSTimeout
				}
				return nil, &DialError{Err: errors.Join(ErrConnectionAttempts, cause)}
			}
			timer := time.NewTimer(managedRetryPause)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, &DialError{Err: ctx.Err()}
			case <-timer.C:
			}
			continue
		}
		if raw == nil {
			return nil, &DialError{Err: ErrHTTPSTransport}
		}
		conn := tls.Client(raw, m.config.Clone())
		rawErr := conn.HandshakeContext(ctx)
		ctxErr := establishmentContextErr(ctx)
		err = rawErr
		if ctxErr != nil {
			err = ctxErr
		}
		if err != nil {
			helloWritten := false
			if marker, ok := raw.(interface{ ECHClientHelloWritten() bool }); ok {
				helloWritten = marker.ECHClientHelloWritten()
			}
			_ = raw.Close()
			if m.echFallback != nil && !fallbackUsed {
				var remaining time.Duration
				hasDeadline := false
				if deadline, ok := parent.Deadline(); ok {
					remaining = time.Until(deadline)
					hasDeadline = true
				}
				decision := classifyECHFallback(rawErr, ctxErr, parent.Err(), echFallbackEvidence{
					HelloWritten:      helloWritten,
					ParentRemaining:   remaining,
					ParentHasDeadline: hasDeadline,
				})
				if decision.Retry {
					fallbackUsed = true
					return m.connectECHFallback(parent, route, observeOutcome, decision.Class)
				}
			}
			if observeOutcome != nil && routeAuthenticationFailure(err) {
				if canceled := observeOutcome(ctx, route, false); canceled != nil {
					return nil, &DialError{Err: canceled}
				}
			}
			return nil, &DialError{Err: classifyHTTPSError(err)}
		}
		return m.handoffManaged(ctx, route, raw, conn, m.config, observeOutcome)
	}
	return nil, &DialError{Err: ErrConnectionAttempts}
}

// echFailureClass names the handshake outcome that can start the single
// plain-TLS retry. Only failures before application data, after an ECH
// ClientHello was sent, are eligible.
type echFailureClass string

const (
	echClassNone              echFailureClass = "none"
	echClassRejection         echFailureClass = "ech_rejection"
	echClassServerNoECHKeys   echFailureClass = "server_no_ech_keys"
	echClassParameterMismatch echFailureClass = "parameter_mismatch"
	echClassClientHello       echFailureClass = "handshake_failure_on_client_hello"
	echClassRST               echFailureClass = "rst_before_app_data"
	echClassTimeout           echFailureClass = "handshake_timeout"
	echClassCertificate       echFailureClass = "certificate"
	echClassPolicy            echFailureClass = "policy"
	echClassCanceled          echFailureClass = "canceled"
)

type echFallbackDecision struct {
	Class  echFailureClass
	Retry  bool
	Reason string
}

// echFallbackEvidence is the positive marker collected before the handshake
// error. HelloWritten is true only after helloGuard wrote a complete ECH
// ClientHello to the socket; without it a generic handshake failure cannot be
// blamed on ECH. ParentRemaining is the time left before the caller's deadline.
type echFallbackEvidence struct {
	HelloWritten      bool
	ParentRemaining   time.Duration
	ParentHasDeadline bool
}

// tlsAlertCode returns the alert code from a local tls.AlertError or from a
// remote "remote error: tls: ..." net.OpError. Go wraps remote alerts in the
// unexported tls.alert uint8 type, so reflection reads that numeric code.
func tlsAlertCode(err error) (uint8, bool) {
	var alert tls.AlertError
	if errors.As(err, &alert) {
		return uint8(alert), true
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "remote error" && op.Err != nil {
		v := reflect.ValueOf(op.Err)
		if v.Kind() == reflect.Uint8 {
			return uint8(v.Uint()), true
		}
	}
	return 0, false
}

func isCertificateFailure(err error) bool {
	var verification *tls.CertificateVerificationError
	var name x509.HostnameError
	var authority x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	return errors.As(err, &verification) || errors.As(err, &name) || errors.As(err, &authority) || errors.As(err, &invalid)
}

func isPolicyFailure(err error) bool {
	for _, target := range []error{
		ErrClientHelloPolicy, ErrHTTPSECHRequired, ErrHTTPSAuthority, ErrRouteDenied,
		ErrConnectionPolicy, ErrManagedHTTPSUsed, ErrHTTPSClosed, ErrHTTPSRequest,
		ErrHTTPSRedirect, ErrHTTPSUpgrade, ErrHTTPSRoots,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// classifyECHFallback separates a confirmed ECH failure from a network or
// parameter failure. The table is documented in
// docs/transport-profile-0.1.0-draft.md. Certificate, policy, caller
// cancellation, parameter mismatch and post-connection failures never retry.
// The positive marker for an ECH rejection is a *tls.ECHRejectionError (or
// ErrHTTPSECHRejected) or TLS alert_ech_required (121); a plain TLS alert for
// version, cipher, SNI or ALPN is a parameter mismatch. The generic
// ClientHello failure class requires HelloWritten=true, i.e. helloGuard saw a
// complete ECH ClientHello leave the socket.
func classifyECHFallback(err, ctxErr, parentErr error, evidence echFallbackEvidence) echFallbackDecision {
	if err == nil {
		return echFallbackDecision{Class: echClassNone, Reason: "no handshake error"}
	}
	if parentErr != nil {
		return echFallbackDecision{Class: echClassCanceled, Reason: "caller context ended"}
	}
	if isPolicyFailure(err) {
		return echFallbackDecision{Class: echClassPolicy, Reason: "local policy or configuration error"}
	}
	if isCertificateFailure(err) {
		return echFallbackDecision{Class: echClassCertificate, Reason: "certificate verification failed"}
	}
	budgetOK := func() (bool, string) {
		if evidence.ParentHasDeadline && evidence.ParentRemaining < echFallbackMinBudget {
			return false, fmt.Sprintf("parent deadline leaves less than %s for retry", echFallbackMinBudget)
		}
		return true, ""
	}
	var rejection *tls.ECHRejectionError
	if errors.As(err, &rejection) {
		if len(rejection.RetryConfigList) == 0 {
			if ok, why := budgetOK(); !ok {
				return echFallbackDecision{Class: echClassServerNoECHKeys, Reason: "ECH rejected without retry_configs; " + why}
			}
			return echFallbackDecision{Class: echClassServerNoECHKeys, Retry: true, Reason: "ECH rejected without retry_configs: server has no matching ECH keys"}
		}
		if ok, why := budgetOK(); !ok {
			return echFallbackDecision{Class: echClassRejection, Reason: "ECH rejected with retry_configs; " + why}
		}
		return echFallbackDecision{Class: echClassRejection, Retry: true, Reason: "server rejected ECH and offered retry_configs"}
	}
	if errors.Is(err, ErrHTTPSECHRejected) {
		if ok, why := budgetOK(); !ok {
			return echFallbackDecision{Class: echClassRejection, Reason: "ECH rejected; " + why}
		}
		return echFallbackDecision{Class: echClassRejection, Retry: true, Reason: "ECH rejection signal from the transport"}
	}
	if errors.Is(err, context.Canceled) {
		return echFallbackDecision{Class: echClassCanceled, Reason: "caller canceled the handshake"}
	}
	if code, ok := tlsAlertCode(err); ok {
		if code == echAlertRequired {
			if ok, why := budgetOK(); !ok {
				return echFallbackDecision{Class: echClassRejection, Reason: "TLS alert_ech_required; " + why}
			}
			return echFallbackDecision{Class: echClassRejection, Retry: true, Reason: "TLS alert_ech_required (121) after ECH ClientHello"}
		}
		return echFallbackDecision{Class: echClassParameterMismatch, Reason: fmt.Sprintf("TLS alert %d indicates parameter mismatch (version, cipher, SNI or ALPN)", code)}
	}
	var network net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctxErr, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()) {
		if ok, why := budgetOK(); !ok {
			return echFallbackDecision{Class: echClassTimeout, Reason: "handshake timed out; " + why}
		}
		return echFallbackDecision{Class: echClassTimeout, Retry: true, Reason: "handshake timed out before application data"}
	}
	if isResetError(err) {
		if ok, why := budgetOK(); !ok {
			return echFallbackDecision{Class: echClassRST, Reason: "RST before application data; " + why}
		}
		return echFallbackDecision{Class: echClassRST, Retry: true, Reason: "RST before application data"}
	}
	if evidence.HelloWritten {
		return echFallbackDecision{Class: echClassClientHello, Reason: "ECH ClientHello sent, handshake failed without confirmed ECH rejection marker; treated as parameter mismatch"}
	}
	return echFallbackDecision{Class: echClassParameterMismatch, Reason: "handshake failed without confirmed ECH rejection or ECH ClientHello marker"}
}

// connectECHFallback performs at most one plain-TLS retry on the same route.
// The retry gets its own bounded timeout from the caller's parent context, so
// a handshake timeout can still be followed by one plain attempt. The delay is
// randomized so a fixed retry offset does not become a stable traffic mark.
// The event is logged with its failure class; a failed retry is terminal.
func (m *ConnectionManager) connectECHFallback(parent context.Context, route Route, observeOutcome func(context.Context, Route, bool) error, class echFailureClass) (*ManagedHTTPSClient, error) {
	fb := m.echFallback
	if fb == nil || fb.config == nil || fb.dial == nil {
		return nil, &DialError{Err: ErrHTTPSECHRejected}
	}
	if deadline, ok := parent.Deadline(); ok && time.Until(deadline) < echFallbackMinBudget {
		return nil, &DialError{Err: context.DeadlineExceeded}
	}
	log.Printf("transport: ECH fallback ladder fired: class=%s, one plain TLS retry", class)
	ctx, cancel := context.WithTimeout(parent, m.timeout)
	defer cancel()
	timer := time.NewTimer(echFallbackDelayFunc())
	select {
	case <-ctx.Done():
		timer.Stop()
		return nil, &DialError{Err: ctx.Err()}
	case <-timer.C:
	}
	raw, err := fb.dial(ctx, "tcp", route.Endpoint().String())
	if err != nil && raw != nil {
		_ = raw.Close()
		raw = nil
	}
	if canceled := establishmentContextErr(ctx); canceled != nil {
		if raw != nil {
			_ = raw.Close()
		}
		return nil, &DialError{Err: canceled}
	}
	if err != nil {
		return nil, &DialError{Err: classifyHTTPSError(err)}
	}
	if raw == nil {
		return nil, &DialError{Err: ErrHTTPSTransport}
	}
	conn := tls.Client(raw, fb.config.Clone())
	err = conn.HandshakeContext(ctx)
	if canceled := establishmentContextErr(ctx); canceled != nil {
		err = canceled
	}
	if err != nil {
		_ = raw.Close()
		if observeOutcome != nil && routeAuthenticationFailure(err) {
			if canceled := observeOutcome(ctx, route, false); canceled != nil {
				return nil, &DialError{Err: canceled}
			}
		}
		return nil, &DialError{Err: classifyHTTPSError(err)}
	}
	return m.handoffManaged(ctx, route, raw, conn, fb.config, observeOutcome)
}

// handoffManaged transfers an authenticated TLS connection to the HTTP/1.1 SDK.
// Neither dial hook can establish a new socket, so internal net/http retries
// cannot create a second connection or replay a body.
func (m *ConnectionManager) handoffManaged(ctx context.Context, route Route, raw net.Conn, conn *tls.Conn, config *tls.Config, observeOutcome func(context.Context, Route, bool) error) (*ManagedHTTPSClient, error) {
	sdk, err := newHTTPSClient(route, config.Clone())
	if err != nil {
		_ = raw.Close()
		return nil, &DialError{Err: classifyHTTPSError(err)}
	}
	sdk.padRequest = m.padRequest
	var handed atomic.Bool
	sdk.transport.DisableKeepAlives = true
	sdk.transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, ErrHTTPSAuthority
	}
	sdk.transport.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if network != "tcp" || !sdk.matchesAuthority(addr) {
			return nil, ErrHTTPSAuthority
		}
		if handed.Swap(true) {
			return nil, ErrManagedHTTPSUsed
		}
		return conn, nil
	}
	if err := establishmentContextErr(ctx); err != nil {
		_ = sdk.Close()
		_ = raw.Close()
		return nil, &DialError{Err: err}
	}
	if observeOutcome != nil {
		if err := observeOutcome(ctx, route, true); err != nil {
			_ = sdk.Close()
			_ = raw.Close()
			return nil, &DialError{Err: err}
		}
	}
	return &ManagedHTTPSClient{sdk: sdk, raw: raw}, nil
}

// ManagedHTTPSClient owns a single pre-established connection and accepts at
// most one Do call. It must not be copied. Close is safe during Do and must
// also be called if the connection is never used.
type ManagedHTTPSClient struct {
	sdk    *HTTPSClient
	raw    net.Conn
	used   atomic.Bool
	closed atomic.Bool
	once   sync.Once
}

// Do delegates to the existing SDK, with no request replay or reconnect. It
// consumes the connection even on a failed request. The caller owns any
// returned response body and must close both that body and the client.
func (c *ManagedHTTPSClient) Do(req *http.Request) (*http.Response, error) {
	reject := func(err error) (*http.Response, error) {
		if req != nil && req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, &RoundTripError{Err: err}
	}
	if c == nil || c.sdk == nil || c.closed.Load() {
		return reject(ErrHTTPSClosed)
	}
	if c.used.Swap(true) {
		return reject(ErrManagedHTTPSUsed)
	}
	if req != nil {
		req = req.Clone(req.Context())
		req.GetBody = nil
		req.Close = true
	}
	resp, err := c.sdk.Do(req)
	if err != nil {
		_ = c.Close()
	}
	return resp, err
}

// Close cancels the SDK and closes the socket even if it was never handed to
// the HTTP transport. It is idempotent and does not expose raw socket errors.
func (c *ManagedHTTPSClient) Close() error {
	if c != nil {
		c.once.Do(func() {
			c.closed.Store(true)
			if c.sdk != nil {
				_ = c.sdk.Close()
			}
			if c.raw != nil {
				_ = c.raw.Close()
			}
		})
	}
	return nil
}
