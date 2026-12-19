package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"slices"
	"sync"
	"time"
)

const maxRouteHistoryTTL = 24 * time.Hour

// AdaptiveConnector is an opt-in connection establisher bound to one immutable
// ConnectionManager. It retains at most one establishment outcome per
// authorized Route.
// It is safe for concurrent use and must not be copied. It never discovers
// routes, probes the network, retries HTTP, or changes TLS policy.
// The zero value is not usable.
type AdaptiveConnector struct {
	manager *ConnectionManager
	ttl     time.Duration
	now     func() time.Time

	mu      sync.Mutex
	history map[Route]routeObservation
}

type routeObservation struct {
	success bool
	at      time.Time
}

// NewAdaptiveConnector creates independent, initially empty history. TTL must
// be positive and at most 24 hours. Construction performs no network I/O.
// Only Connect calls through this object contribute observations.
func NewAdaptiveConnector(manager *ConnectionManager, ttl time.Duration) (*AdaptiveConnector, error) {
	if manager == nil || manager.config == nil || len(manager.allowed) == 0 || len(manager.allowed) > maxManagedRoutes || ttl <= 0 || ttl > maxRouteHistoryTTL {
		return nil, ErrConnectionPolicy
	}
	return &AdaptiveConnector{manager: manager, ttl: ttl, now: time.Now, history: make(map[Route]routeObservation)}, nil
}

// Connect validates and copies the full caller-supplied sequence before I/O.
// Recent authenticated success precedes unknown/expired history, then failure.
// Ties preserve caller order. Ranking is a snapshot for this call only.
// Establishment uses the manager's existing shared deadline, per-attempt
// budget, attempt cap and fail-closed TLS/ECH logic. Callers must close the
// returned one-shot client. Do not mutate routes concurrently with Connect.
func (a *AdaptiveConnector) Connect(parent context.Context, routes []Route) (*ManagedHTTPSClient, error) {
	if a == nil || a.manager == nil || parent == nil {
		return nil, &DialError{Err: ErrConnectionPolicy}
	}
	sequence, err := a.manager.copyConnectionSequence(routes)
	if err != nil {
		return nil, &DialError{Err: err}
	}
	ctx, cancel := context.WithTimeout(parent, a.manager.timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, &DialError{Err: err}
	}
	if err := a.rank(ctx, sequence); err != nil {
		return nil, &DialError{Err: err}
	}
	return a.manager.connectObserved(ctx, sequence, false, a.recordOutcome)
}

// The clock is private and fixed before use; production uses time.Now.
// History locks cover only bounded memory operations, never socket I/O.
func (a *AdaptiveConnector) rank(ctx context.Context, sequence []Route) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	// Lock is not interruptible. Recheck before expiring any observations.
	if err := establishmentContextErr(ctx); err != nil {
		return err
	}
	for route, sample := range a.history {
		age := now.Sub(sample.at)
		if age < 0 || age >= a.ttl {
			delete(a.history, route)
		}
	}
	score := func(route Route) int {
		if sample, ok := a.history[route]; ok {
			if sample.success {
				return -1
			}
			return 1
		}
		return 0
	}
	slices.SortStableFunc(sequence, func(x, y Route) int { return score(x) - score(y) })
	return nil
}

func (a *AdaptiveConnector) recordOutcome(ctx context.Context, route Route, success bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	// The manager validates all routes before invoking this callback. Last
	// recorded outcome wins, even for overlapping establishment calls.
	at := a.now()
	// Recheck under the history lock so a wait cannot turn an expired
	// operation into a sample. This is the observation's commit point.
	if err := establishmentContextErr(ctx); err != nil {
		return err
	}
	a.history[route] = routeObservation{success: success, at: at}
	return nil
}

// Only explicit authentication failures are eligible TLS observations.
// Generic handshake errors can originate in local configuration (for
// example, a malformed ECHConfigList). They remain terminal but neutral.
// Certificate rejection is relative to this manager's trust and clock;
// it does not identify a fault in the remote endpoint.
func routeAuthenticationFailure(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var rejection *tls.ECHRejectionError
	var verification *tls.CertificateVerificationError
	var name x509.HostnameError
	var authority x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	return errors.Is(err, ErrHTTPSECHRejected) || errors.As(err, &rejection) ||
		errors.As(err, &verification) || errors.As(err, &name) ||
		errors.As(err, &authority) || errors.As(err, &invalid)
}
