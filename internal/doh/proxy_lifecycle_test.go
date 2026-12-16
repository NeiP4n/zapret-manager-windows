package doh

import (
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"
)

type lifecycleTransport func(*http.Request) (*http.Response, error)

func (f lifecycleTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProxyStopCancelsExchangeAndClosesAcceptedTCP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	p := &Proxy{URL: "https://fixture.invalid/dns-query", ctx: ctx, cancel: cancel, conns: map[net.Conn]struct{}{}}
	p.client = &http.Client{Transport: lifecycleTransport(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	defer p.Stop()
	if !p.registerTCP(server) {
		t.Fatal("connection not registered")
	}
	finished := make(chan error, 1)
	go func() { _, err := p.exchange(make([]byte, 12)); finished <- err }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("exchange did not start")
	}
	p.Stop()
	p.Stop() // idempotent
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("exchange error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("old HTTP request was not cancelled")
	}
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := client.Read(make([]byte, 1)); err == nil {
		t.Fatal("old TCP connection remained open")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("old TCP connection was not closed")
	}
	if p.registerTCP(server) {
		t.Fatal("accepted after stop")
	}
	if _, err := p.exchange(make([]byte, 12)); !errors.Is(err, context.Canceled) {
		t.Fatalf("new exchange after stop: %v", err)
	}
	if p.handle(make([]byte, 12)) != nil {
		t.Fatal("handled request after stop")
	}
}

func TestProxyStopWakesJanitor(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Proxy{ctx: ctx, cancel: cancel}
	done := make(chan struct{})
	go func() { p.janitor(); close(done) }()
	p.Stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cache janitor survived shutdown")
	}
}

func TestProxyFailedStartAndReuse(t *testing.T) {
	p := &Proxy{}
	if err := p.Start(nil); err == nil {
		t.Fatal("no listeners accepted")
	}
	if !p.stopped || p.ctx.Err() == nil {
		t.Fatal("failed startup left lifetime running")
	}
	p.Stop()
	if err := p.Start(nil); err == nil {
		t.Fatal("stopped proxy reused")
	}
}

func TestProxyInvalidRequestReturnsError(t *testing.T) {
	p := &Proxy{URL: "://invalid", client: &http.Client{Transport: lifecycleTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid request reached transport")
		return nil, nil
	})}}
	if _, err := p.exchangeCtx(context.Background(), make([]byte, 12)); err == nil {
		t.Fatal("invalid URL accepted")
	}
}
