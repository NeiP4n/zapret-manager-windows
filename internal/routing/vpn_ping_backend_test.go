package routing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVPNPingFreshMeasurementsRejectUnavailableNodes(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	var round atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/proxies" {
			fmt.Fprint(w, p1312Proxies)
			return
		}
		switch round.Load() {
		case 0:
			fmt.Fprint(w, `{"node1":25,"unknown":1}`)
		case 1:
			fmt.Fprint(w, `{"node1":-1,"unknown":1}`)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	d, err := VPNPing()
	if err != nil || len(d) != 1 || d["node1"] != 25 {
		t.Fatalf("first run %v %v", d, err)
	}
	round.Store(1)
	d, err = VPNPing()
	if err == nil || !strings.Contains(err.Error(), "ни один") || len(d) != 1 || d["node1"] != 0 {
		t.Fatalf("all nodes dead reported success: %v %v", d, err)
	}
	cached, at := lastPing()
	if at == 0 || cached["node1"] != 0 || len(cached) != 1 {
		t.Fatalf("dead run cache: %v %d", cached, at)
	}
	round.Store(2)
	if _, err := VPNPing(); err == nil {
		t.Fatal("HTTP failure ignored")
	}
	if cached, at := lastPing(); at != 0 || len(cached) != 0 {
		t.Fatalf("stale successful delay after error: %v %d", cached, at)
	}
}

func TestVPNPingCancellationReadinessAndDelay(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	var stage atomic.Int32
	var versionCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			versionCalls.Add(1)
			fmt.Fprint(w, `{"version":"test"}`)
			return
		}
		if r.URL.Path == "/proxies" && stage.Load() == 1 {
			fmt.Fprint(w, p1312Proxies)
			return
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		stage.Store(int32(i))
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		start := time.Now()
		_, err := VPNPingContext(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stage %d: %v", i, err)
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("stage %d ignored parent deadline", i)
		}
		if d, at := lastPing(); at != 0 || len(d) != 0 {
			t.Fatalf("cancelled run published %v %d", d, at)
		}
	}
	if versionCalls.Load() != 0 {
		t.Fatal("cancelled request initiated a diagnostic call")
	}
}

func TestVPNPingLateResultCannotOverwriteNewerCheck(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	firstStarted, release := make(chan struct{}), make(chan struct{})
	var delayCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/proxies" {
			fmt.Fprint(w, p1312Proxies)
			return
		}
		if delayCalls.Add(1) == 1 {
			close(firstStarted)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, `{"node1":1}`)
			return
		}
		fmt.Fprint(w, `{"node1":80}`)
	}))
	defer srv.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := VPNPing(); done <- err }()
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first delay not started")
	}
	d, err := VPNPing()
	if err != nil || d["node1"] != 80 {
		t.Fatalf("second run %v %v", d, err)
	}
	close(release)
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "более новой") {
			t.Fatalf("stale request reported success: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first request did not complete")
	}
	d, _ = lastPing()
	if d["node1"] != 80 {
		t.Fatalf("stale delay overwrote newer result: %v", d)
	}
}
