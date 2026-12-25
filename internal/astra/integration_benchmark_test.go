package astra

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// Benchmark only the local TLS adapter with one fixed loopback endpoint.
// This is not a TUN, ISP, VPN, QUIC or internet throughput benchmark.
func BenchmarkLocalASTRAAdapter(b *testing.B) {
	const payload = 16384
	body := make([]byte, payload)
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.TLS == nil || r.TLS.Version != tls.VersionTLS13 {
			http.Error(w, "wrong target", 400)
			return
		}
		_, _ = w.Write(body)
	}))
	defer origin.Close()
	roots := x509.NewCertPool()
	roots.AddCert(origin.Certificate())
	endpoint := netip.MustParseAddrPort(origin.Listener.Addr().String())
	direct := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", endpoint.String())
	}}
	defer direct.CloseIdleConnections()
	for _, tc := range []struct {
		name      string
		roundTrip func(*http.Request) (*http.Response, error)
	}{
		{"direct_TLS13", direct.RoundTrip}, {"astra_native", func(r *http.Request) (*http.Response, error) { return Native(r, []netip.AddrPort{endpoint}, roots) }},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(payload)
			for i := 0; i < b.N; i++ {
				r, e := http.NewRequestWithContext(b.Context(), http.MethodGet, "https://example.com/fixture", nil)
				if e != nil {
					b.Fatal(e)
				}
				resp, e := tc.roundTrip(r)
				if e != nil {
					b.Fatal(e)
				}
				n, e := io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if e != nil || n != payload || resp.StatusCode != 200 {
					b.Fatalf("bad response: %d bytes, %d, %v", n, resp.StatusCode, e)
				}
			}
		})
	}
}
