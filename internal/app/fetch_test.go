package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Package 1.3.16: the shared fetch-path machinery (fetch.go). Before
// it, subscriptions had the three paths (1.3.9) and everything else —
// component downloads, version checks — had only the direct road.

// dropServer closes every connection without a response — the client
// sees a bare EOF, the live symptom behind both 1.3.9 and 1.3.16.
func dropServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		if conn, _, err := hj.Hijack(); err == nil {
			conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func stubPaths(t *testing.T, d PathDeps) {
	t.Helper()
	old := Paths
	Paths = d
	t.Cleanup(func() { Paths = old })
}

func TestClassifyError(t *testing.T) {
	f := ClassifyError(fmt.Errorf("Get %q: %w", "https://x.test/sub?token=SECRET", io.EOF))
	if f.Class != ClassTransport {
		t.Errorf("EOF class = %v, want transport", f.Class)
	}
	if !strings.Contains(f.Error(), "сервер закрыл соединение") {
		t.Errorf("EOF wording = %q", f.Error())
	}
	if strings.Contains(f.Error(), "SECRET") || strings.Contains(f.Error(), "x.test") {
		t.Errorf("URL leaked into classified error: %q", f.Error())
	}
	dnsErr := &net.DNSError{IsNotFound: true, Name: "gone.test"}
	f = ClassifyError(fmt.Errorf("dial: %w", dnsErr))
	if f.Class != ClassDNS {
		t.Errorf("DNS class = %v, want DNS", f.Class)
	}
}

// The walk order is direct → DoH → SOCKS, a fallback runs only after
// a connection-level death, and the notes fire as the walk moves.
func TestWalkPathsFallbackOrder(t *testing.T) {
	var order []string
	var notes []string
	stubPaths(t, PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string { return []string{"192.0.2.1"} },
		SOCKSAddr: func() string { return "127.0.0.1:1" },
		DialSOCKS: func(ctx context.Context, proxy, target string) (net.Conn, error) {
			return nil, errors.New("no socks")
		},
	})
	attempt := func(ctx context.Context, client *http.Client, path PathKind) (FailClass, error) {
		switch path {
		case PathDirect:
			order = append(order, "direct")
			return ClassTransport, errors.New("cut")
		case PathDoH:
			order = append(order, "doh")
			return ClassAnswered, nil
		}
		order = append(order, "socks")
		return ClassTransport, errors.New("cut")
	}
	class, err := WalkPaths(context.Background(), "https://sub.example.com/x",
		PathBudgets{Direct: time.Second, DoH: time.Second, SOCKS: time.Second},
		PathNotes{ToDoH: "to-doh", ToSOCKS: "to-socks"},
		func(format string, a ...any) { notes = append(notes, fmt.Sprintf(format, a...)) },
		attempt)
	if err != nil || class != ClassAnswered {
		t.Fatalf("walk = (%v, %v)", class, err)
	}
	if strings.Join(order, ",") != "direct,doh" {
		t.Fatalf("order = %v — SOCKS must not run after a DoH success", order)
	}
	if len(notes) != 1 || notes[0] != "to-doh" {
		t.Fatalf("notes = %v", notes)
	}
}

// An answered attempt is final: no fallback is even consulted.
func TestWalkPathsAnsweredIsFinal(t *testing.T) {
	var lookups, socksChecks int64
	stubPaths(t, PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string {
			atomic.AddInt64(&lookups, 1)
			return []string{"192.0.2.1"}
		},
		SOCKSAddr: func() string {
			atomic.AddInt64(&socksChecks, 1)
			return "127.0.0.1:1"
		},
		DialSOCKS: func(ctx context.Context, proxy, target string) (net.Conn, error) {
			return nil, errors.New("no socks")
		},
	})
	_, err := WalkPaths(context.Background(), "https://sub.example.com/x",
		PathBudgets{}, PathNotes{}, nil,
		func(ctx context.Context, client *http.Client, path PathKind) (FailClass, error) {
			return ClassAnswered, &Fail{Class: ClassAnswered, Err: fmt.Errorf("HTTP 404")}
		})
	if err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("err = %v", err)
	}
	if lookups != 0 || socksChecks != 0 {
		t.Fatalf("fallbacks consulted after an answer: lookups=%d socks=%d", lookups, socksChecks)
	}
}

// Download: the direct road drops every connection; through the
// local SOCKS path the file arrives whole.
func TestDownloadViaSOCKSFallback(t *testing.T) {
	drop := dropServer(t)
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "component-bytes")
	}))
	defer good.Close()
	goodAddr := strings.TrimPrefix(good.URL, "http://")
	stubPaths(t, PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string { return nil },
		SOCKSAddr: func() string { return "127.0.0.1:9999" },
		DialSOCKS: func(ctx context.Context, proxy, target string) (net.Conn, error) {
			return net.Dial("tcp", goodAddr)
		},
	})
	dst := filepath.Join(t.TempDir(), "comp.zip")
	if err := Download(context.Background(), drop.URL+"/comp.zip", dst, 2, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	b, err := os.ReadFile(dst)
	if err != nil || string(b) != "component-bytes" {
		t.Fatalf("file = %q, %v", b, err)
	}
}

// Download with every path dead ends in a human error — what
// happened plus what to do — not a raw transport dump.
func TestDownloadAllPathsDeadHumanError(t *testing.T) {
	drop := dropServer(t)
	stubPaths(t, PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string { return nil },
		SOCKSAddr: func() string { return "" },
	})
	dst := filepath.Join(t.TempDir(), "comp.zip")
	err := Download(context.Background(), drop.URL+"/comp.zip", dst, 1, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "не удалось скачать") || !strings.Contains(err.Error(), "Проверьте интернет") {
		t.Fatalf("error is not human/actionable: %q", err.Error())
	}
}

// Download: an HTTP answer (404) is final — the SOCKS path is not
// consulted for a file the server says does not exist.
func TestDownloadAnsweredIsFinal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	var socksChecks int64
	stubPaths(t, PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string { return nil },
		SOCKSAddr: func() string {
			atomic.AddInt64(&socksChecks, 1)
			return "127.0.0.1:9999"
		},
		DialSOCKS: func(ctx context.Context, proxy, target string) (net.Conn, error) {
			return nil, errors.New("must not be called")
		},
	})
	dst := filepath.Join(t.TempDir(), "comp.zip")
	err := Download(context.Background(), srv.URL+"/comp.zip", dst, 1, nil)
	if err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("err = %v", err)
	}
	if socksChecks != 0 {
		t.Fatal("SOCKS consulted after an HTTP answer")
	}
}

// Fetch (lists, catalogs, small files — the last fetcher moved onto
// the helper in 1.3.16): the direct road drops, the body still
// arrives through the SOCKS path.
func TestFetchViaSOCKSFallback(t *testing.T) {
	drop := dropServer(t)
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "list-body")
	}))
	defer good.Close()
	goodAddr := strings.TrimPrefix(good.URL, "http://")
	stubPaths(t, PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string { return nil },
		SOCKSAddr: func() string { return "127.0.0.1:9999" },
		DialSOCKS: func(ctx context.Context, proxy, target string) (net.Conn, error) {
			return net.Dial("tcp", goodAddr)
		},
	})
	b, err := Fetch(context.Background(), drop.URL+"/list.txt", 10*time.Second)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(b) != "list-body" {
		t.Fatalf("body = %q", b)
	}
}

// LatestTag: the direct road drops, the tag still resolves through
// the SOCKS path — the friend's "Не удалось определить версию" case.
func TestLatestTagViaFallback(t *testing.T) {
	drop := dropServer(t)
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/o/r/releases/tag/v9.9.9")
		w.WriteHeader(http.StatusFound)
	}))
	defer good.Close()
	goodAddr := strings.TrimPrefix(good.URL, "http://")
	oldMain := GHMain
	GHMain = drop.URL
	defer func() { GHMain = oldMain }()
	stubPaths(t, PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string { return nil },
		SOCKSAddr: func() string { return "127.0.0.1:9999" },
		DialSOCKS: func(ctx context.Context, proxy, target string) (net.Conn, error) {
			return net.Dial("tcp", goodAddr)
		},
	})
	if tag := LatestTag(context.Background(), "o/r"); tag != "v9.9.9" {
		t.Fatalf("tag = %q, want v9.9.9", tag)
	}
}
