package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// Fetch paths (1.3.16): one shared machinery for "the direct road is
// dead — try another", used by every download the program makes.
// Subscriptions grew the three paths in 1.3.9 (their provider cut the
// bare direct client with a plain EOF); component downloads and
// version checks still had only the direct road, and a friend's
// Zapret2 install hung on "Скачиваем…" for 10+ minutes because of it.
// The paths, in order:
//
//  1. direct, over the hardened HTTP/1.1 client (PathClient);
//  2. direct again, but to addresses resolved through encrypted DNS —
//     a poisoned or hijacked system resolver never gets a say;
//  3. through the local ByeDPI (ciadpi SOCKS5), when it is running —
//     its desync defeats an SNI cut on the target host.
//
// A path runs only when the previous one died at the connection level
// (transport/DNS class). Once the server ANSWERS — any status, any
// page — that answer is final on every path and is what the caller
// reports.
//
// app is the base layer and cannot import the doh/byetube packages
// (they import app), so the providers for paths 2 and 3 are handed
// down through Paths by the assembly layer (core wires them at
// process start). A zero Paths means "direct only" — the honest
// degradation for contexts that never wired providers (unit tests
// stub the fields they exercise).

// Time and size budgets for the path machinery — named once, here
// (R32: no magic values at call sites).
const (
	PathDialTimeout           = 15 * time.Second // one TCP connect on a path
	PathDialTimeoutIP         = 10 * time.Second // one connect to a DoH-resolved address
	PathTLSHandshakeTimeout   = 15 * time.Second
	PathResponseHeaderTimeout = 30 * time.Second
	DoHLookupTimeout          = 10 * time.Second // the encrypted-DNS lookup itself
	DownloadAttemptTimeout    = 3 * time.Minute  // ONE download attempt, any path
	LatestTagDirectBudget     = 12 * time.Second // version check, direct path
	LatestTagFallbackBudget   = 10 * time.Second // version check, paths 2 and 3
)

// DoH provider for path 2 (the same endpoint and bootstrap the
// subscription fetcher used since 1.3.9).
const DoHProviderURL = "https://dns.google/dns-query"

var DoHBootstrapIPs = []string{"8.8.8.8", "1.1.1.1"}

// FailClass says HOW a fetch attempt ended; it drives the path walk:
// only connection-level deaths (transport, DNS) earn another path.
type FailClass int

const (
	ClassAnswered  FailClass = iota // the server answered (status, page, bad body)
	ClassTransport                  // the connection died before/between bytes (EOF, reset, timeout)
	ClassDNS                        // the host name did not resolve
)

// Fail is one classified fetch failure. Next says another identity or
// path may still succeed (the subscription UA cascade reads it); the
// walk itself looks only at Class.
type Fail struct {
	Next  bool
	Class FailClass
	Err   error
}

func (f *Fail) Error() string { return f.Err.Error() }

// ClassifyError turns a client.Do failure into a Fail: the *url.Error
// wrapper is stripped (it embeds the full URL — tokens must not reach
// logs), a dead name lookup is classed DNS, and a bare EOF gets the
// plain wording the panel has shown since 1.3.9.
func ClassifyError(err error) *Fail {
	cause := err
	var ue *url.Error
	if errors.As(err, &ue) {
		cause = ue.Err
	}
	class := ClassTransport
	var dnsErr *net.DNSError
	if errors.As(cause, &dnsErr) {
		class = ClassDNS
	}
	if errors.Is(cause, io.EOF) || errors.Is(cause, io.ErrUnexpectedEOF) {
		return &Fail{Next: true, Class: class, Err: fmt.Errorf("соединение не удалось: сервер закрыл соединение")}
	}
	return &Fail{Next: true, Class: class, Err: fmt.Errorf("соединение не удалось: %v", cause)}
}

// PathClient builds the hardened client for one fetch path. HTTP/1.1
// only, on purpose: the default client's HTTP/2 negotiation is
// dropped mid-handshake by some provider fronts — the connection dies
// before any response byte (a bare EOF), below HTTP, where no header
// can change it. The client itself is proxy-free (the manager IS the
// proxy layer); the walk's direct path adds the environment proxy
// back in directPathClient, with the reasoning recorded there.
func PathClient(dial func(ctx context.Context, network, addr string) (net.Conn, error)) *http.Client {
	tr := &http.Transport{
		Proxy:                 nil,
		ForceAttemptHTTP2:     false,
		TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout:   PathTLSHandshakeTimeout,
		ResponseHeaderTimeout: PathResponseHeaderTimeout,
		MaxIdleConns:          2,
		IdleConnTimeout:       30 * time.Second,
	}
	if dial != nil {
		tr.DialContext = dial
	} else {
		tr.DialContext = (&net.Dialer{Timeout: PathDialTimeout, KeepAlive: 30 * time.Second}).DialContext
	}
	return &http.Client{Transport: tr}
}

// IPPathClient dials the given addresses directly while TLS keeps the
// real host name (SNI + certificate check) — the system resolver's
// answer is never consulted on this path.
func IPPathClient(u *url.URL, ips []string) *http.Client {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	client := PathClient(func(ctx context.Context, network, _ string) (net.Conn, error) {
		d := &net.Dialer{Timeout: PathDialTimeoutIP}
		var lastErr error
		for _, ip := range ips {
			conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip, port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, lastErr
	})
	client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: u.Hostname(),
		NextProtos: []string{"http/1.1"},
	}
	return client
}

// SOCKSPathClient fetches through a SOCKS5 proxy: the dial function
// receives the target address (host:port from the request URL) and
// returns the tunnelled connection.
func SOCKSPathClient(dial func(ctx context.Context, target string) (net.Conn, error)) *http.Client {
	return PathClient(func(ctx context.Context, _, target string) (net.Conn, error) {
		return dial(ctx, target)
	})
}

// PathDeps are the providers for paths 2 and 3, wired by core.
type PathDeps struct {
	LookupIPs func(ctx context.Context, host string) []string                   // encrypted-DNS resolution; nil/empty = path 2 unavailable
	SOCKSAddr func() string                                                     // local ByeDPI address; "" = path 3 unavailable
	DialSOCKS func(ctx context.Context, proxy, target string) (net.Conn, error) // SOCKS5 dial through SOCKSAddr
}

var Paths PathDeps

// PathKind identifies a path in attempt callbacks.
type PathKind int

const (
	PathDirect PathKind = iota
	PathDoH
	PathSOCKS
)

// PathBudgets caps each path's total time; a zero budget leaves the
// path bounded only by the caller's context and the attempt itself.
type PathBudgets struct{ Direct, DoH, SOCKS time.Duration }

// PathNotes are the user-facing lines announced when the walk moves
// to a fallback path ("" = silent). The wording is the caller's: a
// subscription and a component download announce themselves in their
// own words.
type PathNotes struct{ ToDoH, ToSOCKS string }

// PathAttempt performs the caller's request over one path's client
// and reports how it ended. A nil error is success; ClassAnswered
// ends the walk with that error (the server's answer is final).
type PathAttempt func(ctx context.Context, client *http.Client, path PathKind) (FailClass, error)

func runPathAttempt(ctx context.Context, budget time.Duration, attempt PathAttempt, client *http.Client, path PathKind) (FailClass, error) {
	if budget > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, budget)
		defer cancel()
	}
	return attempt(ctx, client, path)
}

// directPathClient is the walk's path-1 client: the hardened
// transport plus the environment proxy, which the pre-1.3.16 default
// client honored everywhere (Fetch/Download/LatestTag all used it).
// A working proxy is a legitimate direct road; a broken one dies at
// the connection level and the walk leaves it behind — paths 2 and 3
// are proxy-free BY CONSTRUCTION (they dial resolved addresses and
// the local SOCKS directly, where a proxy would corrupt the dial),
// so the 1.3.9 stray-proxy failure mode still cannot trap a
// download: it costs one bounded direct pass, then the rescue paths
// run clean.
func directPathClient() *http.Client {
	c := PathClient(nil)
	c.Transport.(*http.Transport).Proxy = http.ProxyFromEnvironment
	return c
}

// WalkPaths runs attempt over path 1, then — only on a connection-
// level death — over paths 2 and 3 when their providers are wired.
// It returns the last attempt's class and error.
func WalkPaths(ctx context.Context, rawurl string, b PathBudgets, notes PathNotes, note func(string, ...any), attempt PathAttempt) (FailClass, error) {
	say := func(format string, a ...any) {
		if note != nil {
			note(format, a...)
		}
	}
	class, err := runPathAttempt(ctx, b.Direct, attempt, directPathClient(), PathDirect)
	if err == nil || class == ClassAnswered {
		return class, err
	}
	u, perr := url.Parse(rawurl)
	if perr == nil && Paths.LookupIPs != nil {
		if ips := Paths.LookupIPs(ctx, u.Hostname()); len(ips) > 0 {
			if notes.ToDoH != "" {
				say("%s", notes.ToDoH)
			}
			class, err = runPathAttempt(ctx, b.DoH, attempt, IPPathClient(u, ips), PathDoH)
			if err == nil || class == ClassAnswered {
				return class, err
			}
		}
	}
	if Paths.SOCKSAddr != nil && Paths.DialSOCKS != nil {
		if addr := Paths.SOCKSAddr(); addr != "" {
			if notes.ToSOCKS != "" {
				say("%s", notes.ToSOCKS)
			}
			client := SOCKSPathClient(func(c context.Context, target string) (net.Conn, error) {
				return Paths.DialSOCKS(c, addr, target)
			})
			class, err = runPathAttempt(ctx, b.SOCKS, attempt, client, PathSOCKS)
			if err == nil || class == ClassAnswered {
				return class, err
			}
		}
	}
	return class, err
}
