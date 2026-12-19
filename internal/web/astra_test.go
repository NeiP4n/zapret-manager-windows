package web

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/astra"
)

func TestASTRAJobAPI(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Fatal("requires temporary ZM_BASE")
	}
	registerAll()
	h := routes["astra_check"]
	if h == nil {
		t.Fatal("missing ASTRA check")
	}
	if _, err := h(t.Context(), Args{"target": "elsewhere.test"}); err == nil {
		t.Fatal("accepted custom destination")
	}
	reply, err := h(t.Context(), Args{})
	if err != nil || reply.(M)["job"] != "astra_check" {
		t.Fatalf("start: %v %v", reply, err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		st := app.JobState("astra_check")
		if !st.Running {
			if st.Failed {
				t.Fatalf("job failed: %+v", st)
			}
			return
		}
		if time.Now().After(deadline) {
			app.CancelJob("astra_check")
			t.Fatal("job stuck")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestASTRAAssetEndpoints(t *testing.T) {
	var addresses []netip.Addr
	for _, s := range []string{"127.0.0.1", "::1", "10.0.0.1", "::ffff:192.168.0.1", "100.65.0.1", "fe80::1", "fc00::1", "169.254.0.1", "224.0.0.1", "0.0.0.0"} {
		addresses = append(addresses, netip.MustParseAddr(s))
	}
	if _, err := assetEndpoints(addresses); err == nil {
		t.Fatal("accepted local destination")
	}
	for i := 1; i < 20; i++ {
		ip := netip.AddrFrom4([4]byte{192, 0, 2, byte(i)})
		addresses = append(addresses, ip, ip)
	}
	endpoints, err := assetEndpoints(addresses)
	if err != nil || len(endpoints) != astra.MaxEndpoints || endpoints[1].String() != "192.0.2.2:443" {
		t.Fatalf("%v %v", endpoints, err)
	}
}

func TestASTRAInstallOptions(t *testing.T) {
	for _, a := range []Args{{}, {"astra": false}, {"confirm": false}, {"confirm": true, "astra": "no"}, {"confirm": true, "url": "https://example.test"}} {
		if _, err := consoleInstallOptions(a); err == nil {
			t.Fatalf("accepted %v", a)
		}
	}
	for _, a := range []Args{{"confirm": true, "astra": false}, {"confirm": true}, {"confirm": true, "astra": true}} {
		opts, err := consoleInstallOptions(a)
		if err != nil || (opts.transport == http.DefaultTransport) != (a["astra"] == false) {
			t.Fatalf("invalid choice: %v", a)
		}
	}
}

func TestASTRACompanion(t *testing.T) {
	const payload = "companion"
	want := sha256.Sum256([]byte(payload))
	for _, tc := range []string{"present", "missing", "wrong", "directory", "cancel"} {
		t.Run(tc, func(t *testing.T) {
			dir := t.TempDir()
			name := filepath.Join(dir, "zmc.exe")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var err error
			switch tc {
			case "present":
				err = os.WriteFile(name, []byte(payload), 0600)
			case "wrong":
				err = os.WriteFile(name, []byte("corrupt"), 0600)
			case "directory":
				err = os.Mkdir(name, 0700)
			case "cancel":
				cancel()
			}
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			body, err := loadPinnedConsole(ctx, dir, "1.3.21", want, fakeConsoleTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
			}))
			success := tc == "present" || tc == "missing"
			if (err == nil) != success || (success && string(body) != payload) || (tc == "missing" && calls != 1) || (tc != "missing" && calls != 0) {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			if success && verifyConsoleExecutable(body) == nil {
				t.Error("non-PE accepted")
			}
		})
	}
}

// Simulate the release redirect without external traffic. Only the socket
// endpoint and roots are local. SNI, Host, path and digest use the real adapter.
func TestASTRARelease(t *testing.T) {
	const host = "release-assets.githubusercontent.com"
	const payload = "verified release fixture"
	want := sha256.Sum256([]byte(payload))
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{host}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []string{"verified", "untrusted", "wrongName", "wrongDigest", "crossOrigin", "proxy", "cancel"} {
		t.Run(tc, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			var hits atomic.Int32
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Method != "GET" || r.Host != host || r.TLS == nil || r.TLS.Version != tls.VersionTLS13 || r.TLS.ServerName != host || r.URL.RequestURI() != "/asset?token=fixture-private" || r.Header.Get("Accept") != "application/octet-stream" {
					t.Error("unexpected HTTPS request")
				}
				switch tc {
				case "crossOrigin":
					http.Redirect(w, r, "https://objects.githubusercontent.com/second", 302)
				case "cancel":
					cancel()
					<-r.Context().Done()
				case "wrongDigest":
					io.WriteString(w, "wrong")
				default:
					io.WriteString(w, payload)
				}
			}))
			srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
			srv.StartTLS()
			defer srv.Close()
			endpoint := netip.MustParseAddrPort(srv.Listener.Addr().String())
			if !endpoint.Addr().IsLoopback() {
				t.Fatal("not loopback")
			}
			calls, resolutions := 0, 0
			asset := host
			if tc == "wrongName" {
				asset = "objects.githubusercontent.com"
			}
			tr := releaseTransport{
				bootstrap: fakeConsoleTransport(func(r *http.Request) (*http.Response, error) {
					calls++
					if calls == 1 && r.URL.String() == consoleReleaseBase+"1.3.21/zmc.exe" {
						return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://" + asset + "/asset?token=fixture-private"}}, Body: http.NoBody, Request: r}, nil
					}
					if tc != "proxy" || r.URL.Host != host {
						t.Error("unexpected fallback")
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
				}),
				proxy: func(*http.Request) (*url.URL, error) {
					if tc == "proxy" {
						return &url.URL{Scheme: "http", Host: "proxy.test"}, nil
					}
					return nil, nil
				},
				resolve: func(_ context.Context, name string) ([]netip.AddrPort, error) {
					resolutions++
					if name != asset {
						t.Error("wrong target")
					}
					return []netip.AddrPort{endpoint}, nil
				},
				roots: func() (*x509.CertPool, error) {
					pool := x509.NewCertPool()
					if tc != "untrusted" {
						pool.AddCert(srv.Certificate())
					}
					return pool, nil
				},
			}
			data, err := fetchPinnedConsole(ctx, "1.3.21", want, tr)
			success := tc == "verified" || tc == "proxy"
			if success != (err == nil) || success && string(data) != payload || !success && len(data) != 0 {
				t.Fatalf("unexpected result: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "fixture-private") {
				t.Error("leaked query")
			}
			if tc == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel: %v", err)
			}
			expectedCalls, expectedDNS, expectedHits := 1, 1, int32(1)
			if tc == "proxy" {
				expectedCalls, expectedDNS, expectedHits = 2, 0, 0
			}
			if tc == "untrusted" || tc == "wrongName" {
				expectedHits = 0
			}
			if hits.Load() != expectedHits || calls != expectedCalls || resolutions != expectedDNS {
				t.Fatalf("GET=%d bootstrap=%d DNS=%d", hits.Load(), calls, resolutions)
			}
		})
	}
}
