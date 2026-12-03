package routing

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// dropConn closes the connection without any response — the client sees
// a bare EOF, exactly what the user's provider did to the 1.3.0 fetcher.
func dropConn(w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, _, err := hj.Hijack()
	if err == nil {
		conn.Close()
	}
}

const fetchBody = "vless://11111111-2222-3333-4444-555555555555@nl.example.com:443?security=tls#NL-FETCH"

// A panel that cuts the connection for the clash.meta identity but
// answers the next one: the cascade must still get the subscription.
func TestFetchSubUACascade(t *testing.T) {
	var uas []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uas = append(uas, r.UserAgent())
		if r.UserAgent() == "clash.meta" {
			dropConn(w)
			return
		}
		fmt.Fprint(w, fetchBody)
	}))
	defer srv.Close()
	body, _, err := fetchSub(context.Background(), srv.URL+"/sub?token=SECRET1")
	if err != nil {
		t.Fatalf("fetchSub: %v", err)
	}
	if body != fetchBody {
		t.Fatalf("body = %q", body)
	}
	if len(uas) < 3 || uas[len(uas)-1] == "clash.meta" {
		t.Fatalf("cascade did not move past clash.meta: %v", uas)
	}
}

// A single transient drop must be healed by the same-identity retry.
func TestFetchSubTransientEOF(t *testing.T) {
	var n int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt64(&n, 1) == 1 {
			dropConn(w)
			return
		}
		fmt.Fprint(w, fetchBody)
	}))
	defer srv.Close()
	body, _, err := fetchSub(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("fetchSub: %v", err)
	}
	if body != fetchBody || n != 2 {
		t.Fatalf("body=%q requests=%d", body, n)
	}
}

// When every identity is cut, the error is Russian, names the host, and
// never carries the token — neither in the returned error nor in the
// persisted LastError.
func TestFetchSubMasksToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dropConn(w)
	}))
	defer srv.Close()
	raw := srv.URL + "/api/sub/SECRETTOKEN123?token=SECRETTOKEN123"
	_, _, err := fetchSub(context.Background(), raw)
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	if strings.Contains(msg, "SECRETTOKEN123") {
		t.Fatalf("token leaked into error: %q", msg)
	}
	if !strings.Contains(msg, "127.0.0.1") {
		t.Fatalf("host missing from error: %q", msg)
	}
	if !strings.Contains(msg, "не удалось скачать подписку") {
		t.Fatalf("error not in plain Russian: %q", msg)
	}
	// setErr scrubs even a raw transport error that embeds the full URL.
	sub := &VPNSub{URL: raw}
	sub.setErr(fmt.Errorf("Get %q: EOF", raw))
	if strings.Contains(sub.LastError, "SECRETTOKEN123") {
		t.Fatalf("token leaked into LastError: %q", sub.LastError)
	}
}

// End to end through VPNUpdate: the stored LastError stays token-free.
func TestVPNUpdateMasksToken(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dropConn(w)
	}))
	defer srv.Close()
	mu.Lock()
	c := Load()
	c.VPN = VPNConfig{Enabled: true, Subs: []VPNSub{
		{ID: "v1", Name: "Токен", URL: srv.URL + "/sub/SECRETTOKEN999?token=SECRETTOKEN999", Enabled: true},
	}}
	_ = save(c)
	mu.Unlock()
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	err := VPNUpdate(context.Background(), "v1", func(string, ...any) {})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "SECRETTOKEN999") {
		t.Fatalf("token leaked into returned error: %q", err)
	}
	got := subByID(Load(), "v1")
	if got == nil || got.LastError == "" {
		t.Fatalf("LastError not recorded: %+v", got)
	}
	if strings.Contains(got.LastError, "SECRETTOKEN999") {
		t.Fatalf("token leaked into LastError: %q", got.LastError)
	}
}
