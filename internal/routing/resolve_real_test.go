package routing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestControllerDNSQueryUsesAuthenticatedEndpoint(t *testing.T) {
	p1312Base(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dns/query" || r.URL.Query().Get("name") != "vpn.example" || r.URL.Query().Get("type") != "A" || r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Errorf("unexpected controller request: %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"Status":0,"Answer":[{"type":5,"data":"alias.example"},{"type":1,"data":"1.1.1.1"}]}`)
	}))
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "test-secret"}); err != nil {
		t.Fatal(err)
	}
	ips, err := queryControllerDNS(context.Background(), "vpn.example")
	if err != nil || !reflect.DeepEqual(ips, []string{"1.1.1.1"}) {
		t.Fatalf("got %v, %v", ips, err)
	}
}

func TestRealEndpointIPsRejectSyntheticAndNormalize(t *testing.T) {
	got := realEndpointIPs([]string{"198.18.0.1", "198.19.255.255", "::ffff:198.18.1.1", "0.0.0.0", "::", "bad", "::ffff:1.1.1.1", "1.1.1.1", "8.8.8.8"})
	want := []string{"1.1.1.1", "8.8.8.8"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestLookupRealEndpoint(t *testing.T) {
	failure := errors.New("unavailable")
	tests := []struct {
		name                     string
		running                  bool
		controllerIPs, systemIPs []string
		controllerErr, systemErr error
		want                     []string
		wantErr                  bool
		systemCalls              int
	}{
		{name: "controller bypasses fake system DNS", running: true, controllerIPs: []string{"8.8.8.8", "1.1.1.1"}, systemIPs: []string{"198.18.1.2"}, want: []string{"1.1.1.1", "8.8.8.8"}},
		{name: "controller unavailable", running: true, controllerErr: failure, systemIPs: []string{"1.1.1.1"}, want: []string{"1.1.1.1"}, systemCalls: 1},
		{name: "controller returns synthetic", running: true, controllerIPs: []string{"198.18.1.2"}, systemIPs: []string{"198.19.0.2"}, wantErr: true, systemCalls: 1},
		{name: "system DNS without controller", systemIPs: []string{"8.8.8.8"}, want: []string{"8.8.8.8"}, systemCalls: 1},
		{name: "system failure", systemErr: failure, wantErr: true, systemCalls: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			ctrl := func(context.Context, string) ([]string, error) {
				if !tt.running {
					t.Fatal("unexpected controller call")
				}
				return tt.controllerIPs, tt.controllerErr
			}
			sys := func(context.Context, string) ([]string, error) { calls++; return tt.systemIPs, tt.systemErr }
			got, err := lookupRealEndpoint(context.Background(), "vpn.example", tt.running, ctrl, sys)
			if (err != nil) != tt.wantErr || !reflect.DeepEqual(got, tt.want) || calls != tt.systemCalls {
				t.Fatalf("got %v, err %v, system calls %d", got, err, calls)
			}
		})
	}
}

func TestResolutionCacheFailureRetriesSooner(t *testing.T) {
	now := time.Now()
	failed := resolveCacheEntry{at: now}
	success := resolveCacheEntry{at: now, ips: []string{"1.1.1.1"}}
	if !failed.fresh(now.Add(14*time.Second)) || failed.fresh(now.Add(15*time.Second)) {
		t.Fatal("failed lookup retry interval incorrect")
	}
	if !success.fresh(now.Add(time.Minute)) || success.fresh(now.Add(resolveCacheTTL)) {
		t.Fatal("successful lookup cache interval incorrect")
	}
}
