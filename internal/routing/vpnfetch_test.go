package routing

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/byetube"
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

// 1.3.9, path 2: the DoH client must land on the resolved address
// directly — the system resolver is never consulted for the name
// (here the name does not resolve at all), the port comes from the
// URL, and the cascade over that client gets the subscription.
// (End-to-end through fetchSub this needs a resolver that fails the
// name; this VM's wildcard DNS resolves everything, so the path's
// machinery is what is pinned here.)
func TestFetchSubDoHClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, fetchBody)
	}))
	defer srv.Close()
	u, err := url.Parse(strings.Replace(srv.URL, "127.0.0.1", "sub.invalid", 1) + "/sub")
	if err != nil {
		t.Fatal(err)
	}
	body, _, err, _ := fetchCascade(context.Background(), u.String(), app.IPPathClient(u, []string{"127.0.0.1"}))
	if err != nil {
		t.Fatalf("cascade over the DoH client: %v", err)
	}
	if body != fetchBody {
		t.Fatalf("body = %q", body)
	}
}

// fakeSOCKS5 is the smallest SOCKS5 server that satisfies
// byetube.DialSOCKS5: no auth, CONNECT to wherever — it always lands
// on the good test server, the way ByeDPI lands on the real provider.
func fakeSOCKS5(t *testing.T, target string) (addr string, closeFn func()) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 258)
				if _, err := io.ReadFull(c, buf[:3]); err != nil { // VER NMETHODS METHODS[1]
					return
				}
				if _, err := c.Write([]byte{5, 0}); err != nil {
					return
				}
				if _, err := io.ReadFull(c, buf[:4]); err != nil { // VER CMD RSV ATYP
					return
				}
				switch buf[3] {
				case 1:
					_, _ = io.ReadFull(c, buf[:4])
				case 3:
					if _, err := io.ReadFull(c, buf[:1]); err != nil {
						return
					}
					_, _ = io.ReadFull(c, buf[:int(buf[0])])
				case 4:
					_, _ = io.ReadFull(c, buf[:16])
				}
				_, _ = io.ReadFull(c, buf[:2]) // port
				up, err := net.Dial("tcp", target)
				if err != nil {
					return
				}
				defer up.Close()
				if _, err := c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
					return
				}
				go io.Copy(up, c)
				io.Copy(c, up)
			}(c)
		}
	}()
	return ln.Addr().String(), func() { ln.Close() }
}

// 1.3.9, path 3: the direct connection is cut for every identity,
// encrypted DNS is no help either — but through the local ByeDPI the
// subscription arrives.
func TestFetchSubViaSOCKS(t *testing.T) {
	var directHits int64
	drop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt64(&directHits, 1)
		dropConn(w)
	}))
	defer drop.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, fetchBody)
	}))
	defer good.Close()
	socksAddr, closeSocks := fakeSOCKS5(t, strings.TrimPrefix(good.URL, "http://"))
	defer closeSocks()
	// 1.3.16: the path providers live in app.Paths (wired by core in
	// production); the test wires its own — no encrypted-DNS rescue,
	// the fake ByeDPI as path 3.
	oldPaths := app.Paths
	app.Paths = app.PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string { return nil },
		SOCKSAddr: func() string { return socksAddr },
		DialSOCKS: byetube.DialSOCKS5,
	}
	defer func() { app.Paths = oldPaths }()
	body, _, err := fetchSub(context.Background(), drop.URL+"/sub")
	if err != nil {
		t.Fatalf("fetchSub via SOCKS: %v", err)
	}
	if body != fetchBody {
		t.Fatalf("body = %q", body)
	}
	if atomic.LoadInt64(&directHits) == 0 {
		t.Fatal("the direct path was never tried — fallback order broken")
	}
}

// 1.3.9: with every path dead the panel error stays human — what
// happened plus what to do next.
func TestFetchSubAllPathsDeadHumanError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dropConn(w)
	}))
	defer srv.Close()
	oldPaths := app.Paths
	app.Paths = app.PathDeps{
		LookupIPs: func(ctx context.Context, host string) []string { return nil },
		SOCKSAddr: func() string { return "" },
	}
	defer func() { app.Paths = oldPaths }()
	_, _, err := fetchSub(context.Background(), srv.URL+"/sub")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "не удалось скачать подписку") || !strings.Contains(err.Error(), "Проверьте интернет") {
		t.Fatalf("error is not human/actionable: %q", err.Error())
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
