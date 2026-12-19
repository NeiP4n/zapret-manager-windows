package app_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/protocol"
	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/transport"
)

func TestASTRALocalJob(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Fatal("set ZM_BASE before starting the test")
	}
	for _, scenario := range []string{"verified", "untrusted", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			name := "astra-selftest-" + scenario
			entered := make(chan struct{}, 1)
			var hits atomic.Int32
			s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if hits.Add(1) != 1 || r.Method != "GET" || r.Host != "example.com" || r.TLS == nil || r.TLS.Version != tls.VersionTLS13 {
					t.Error("unexpected request or retry")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if scenario == "cancel" {
					entered <- struct{}{}
					select {
					case <-r.Context().Done():
					case <-time.After(5 * time.Second):
						t.Error("request not canceled")
					}
					return
				}
				io.WriteString(w, "ASTRA local test")
			}))
			defer s.Close()
			addr := netip.MustParseAddrPort(s.Listener.Addr().String())
			if !addr.Addr().IsLoopback() {
				t.Fatal("requires loopback")
			}
			route, err := transport.NewRoute(protocol.Target{Hostname: "example.com", Port: 443}, addr)
			if err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			if scenario != "untrusted" {
				roots.AddCert(s.Certificate())
			}
			job := func(j *app.Job) error {
				ctx, cancel := context.WithTimeout(j.Ctx(), 5*time.Second)
				defer cancel()
				client, err := transport.NewHTTPSClient(route, roots)
				if err != nil {
					return err
				}
				defer client.Close()
				req, err := http.NewRequestWithContext(ctx, "GET", "https://example.com/check?marker=private-fixture", nil)
				if err != nil {
					return err
				}
				resp, err := client.Do(req)
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
				if err != nil {
					return err
				}
				if resp.StatusCode != http.StatusOK || string(b) != "ASTRA local test" {
					return fmt.Errorf("unexpected response")
				}
				return nil
			}
			var log strings.Builder
			done := make(chan error, 1)
			go func() {
				done <- app.RunJobSync(name, "Локальная проверка ASTRA", job, func(l string) { log.WriteString(l) })
			}()
			if scenario == "cancel" {
				select {
				case <-entered:
					if !app.CancelJob(name) {
						t.Fatal("job not running")
					}
				case err := <-done:
					t.Fatalf("job ended before cancellation: %v", err)
				case <-time.After(6 * time.Second):
					t.Fatal("handler did not start")
				}
			}
			select {
			case err = <-done:
			case <-time.After(7 * time.Second):
				t.Fatal("job did not terminate")
			}
			st := app.JobState(name)
			if st.Running || strings.Contains(log.String(), "private-fixture") {
				t.Fatal("unfinished job or request data in log")
			}
			switch scenario {
			case "verified":
				if err != nil || st.Failed || hits.Load() != 1 {
					t.Fatalf("verified delivery: %v", err)
				}
			case "untrusted":
				if !errors.Is(err, transport.ErrHTTPSCertificate) || !st.Failed || hits.Load() != 0 {
					t.Fatalf("trust failure: %v", err)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) || hits.Load() != 1 {
					t.Fatalf("cancellation: %v", err)
				}
			}
		})
	}
}
