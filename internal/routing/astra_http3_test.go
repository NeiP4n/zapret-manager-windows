//go:build astra_http3

package routing

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

// Extra test dependency only. Run with -modfile=scripts/http3.mod.
func TestASTRAHTTP3(t *testing.T) {
	cert := httptest.NewTLSServer(http.NotFoundHandler())
	defer cert.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert.Certificate())
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	server := &http3.Server{TLSConfig: &tls.Config{Certificates: cert.TLS.Certificates}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 3 || r.Host != "example.com" || r.TLS.Version != tls.VersionTLS13 {
			http.Error(w, "wrong transport", 400)
			return
		}
		io.WriteString(w, "ASTRA QUIC")
	})}
	go server.Serve(pc)
	defer server.Close()
	addr, c := startDatagramFixture(t, pc.LocalAddr().String())
	tr := &http3.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, Dial: func(ctx context.Context, _ string, tc *tls.Config, qc *quic.Config) (*quic.Conn, error) {
		return quic.DialAddr(ctx, addr.String(), tc, qc)
	}}
	defer tr.Close()
	client := &http.Client{Transport: tr, Timeout: 6 * time.Second}
	for i := 0; i < 5; i++ {
		resp, err := client.Get("https://example.com/")
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(b) != "ASTRA QUIC" || resp.ProtoMajor != 3 {
			t.Fatal(err, resp.Status)
		}
	}
	st := c.desktop.Metrics()
	if st.UDPSent == 0 || st.UDPReceived == 0 || st.UDPFailed != 0 || st.Opened != 0 {
		t.Fatal(st)
	}
	t.Logf("HTTP/3 x5 through UDP with TLS 1.3, %+v", st)
}
