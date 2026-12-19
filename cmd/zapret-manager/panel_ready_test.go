package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type panelRoundTripFunc func(*http.Request) (*http.Response, error)

func (f panelRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWaitPanelReadyRequiresOK(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	calls := 0
	client := &http.Client{Transport: panelRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		code := http.StatusInternalServerError
		if calls == 2 {
			code = http.StatusNotFound
		}
		if calls == 3 {
			code = http.StatusOK
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	if err := waitPanelReady(ctx, client, "http://fixture.invalid/pac", time.Millisecond); err != nil || calls != 3 {
		t.Fatalf("err=%v calls=%d, want success after 3 responses", err, calls)
	}
}

func TestWaitPanelReadyBoundsSilentResponse(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	client := &http.Client{Transport: panelRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	if err := waitPanelReady(ctx, client, "http://fixture.invalid/pac", time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline error, got %v", err)
	}
}

func TestWaitPanelReadyNeverAcceptsErrorStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	client := &http.Client{Transport: panelRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	if err := waitPanelReady(ctx, client, "http://fixture.invalid/pac", time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline error, got %v", err)
	}
}
