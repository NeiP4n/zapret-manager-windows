package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

func vpnSelectionFixture(t *testing.T, srv *httptest.Server) Config {
	t.Helper()
	p1312Base(t)
	p1317Proc(t, true)
	old := Load()
	oldDirect := app.S().DirectAll
	if _, err := app.UpdateChecked(func(s *app.Settings) { s.DirectAll = false }); err != nil {
		t.Fatal(err)
	}
	const id = "selection-concurrency-test"
	if err := saveCache(id, []ParsedNode{goodNode("A"), goodNode("B")}); err != nil {
		t.Fatal(err)
	}
	c := Config{CtrlPort: p1312Port(t, srv), Secret: "test", VPN: VPNConfig{Enabled: true, Subs: []VPNSub{{ID: id, Name: "test", Enabled: true}}, ActiveSub: id, ActiveName: "A"}}
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := save(old); err != nil {
			t.Error(err)
		}
		app.Remove(vpnCachePath(id))
		if _, err := app.UpdateChecked(func(s *app.Settings) { s.DirectAll = oldDirect }); err != nil {
			t.Error(err)
		}
	})
	return c
}

func TestVPNSelectionHungPutDoesNotBlockConfigOrCommitCancelledWaiter(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.URL.Path != "/proxies/VPN" {
			w.WriteHeader(404)
			return
		}
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		if requests.Add(1) == 1 {
			if body.Name != "A" {
				t.Errorf("first selection = %s", body.Name)
			}
			close(started)
			select {
			case <-r.Context().Done():
				return
			case <-release:
				return
			}
		}
		if body.Name != "B" {
			t.Errorf("next selection = %s", body.Name)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	defer close(release)
	vpnSelectionFixture(t, srv)
	firstCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	firstDone := make(chan error, 1)
	go func() { firstDone <- VPNSelectContext(firstCtx, "A") }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first PUT did not start")
	}

	// The PUT is in flight, but unrelated settings still have access to mu.
	changed := make(chan error, 1)
	go func() { changed <- VPNSetAuto("6h") }()
	select {
	case err := <-changed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("hung controller blocked config writer")
	}

	// A second tab with an expiring context must not save its choice.
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	begin := time.Now()
	err := VPNSelectContext(ctx, "B")
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued request: %v", err)
	}
	if time.Since(begin) > 600*time.Millisecond {
		t.Fatal("queue exceeded deadline")
	}
	if c := Load(); c.VPN.ActiveName != "A" || c.VPN.AutoUpdate != "6h" {
		t.Fatalf("cancelled waiter changed config: %+v", c.VPN)
	}
	select {
	case err := <-firstDone:
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "сохранён") {
			t.Fatalf("hung PUT error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hung PUT did not release gate")
	}
	if requests.Load() != 1 {
		t.Fatalf("unexpected repeated PUT: %d", requests.Load())
	}
	if err := VPNSelect("B"); err != nil {
		t.Fatal(err)
	}
	if c := Load(); c.VPN.ActiveName != "B" || c.VPN.AutoUpdate != "6h" {
		t.Fatalf("new selection lost other settings: %+v", c.VPN)
	}
	if requests.Load() != 2 {
		t.Fatalf("controller requests=%d", requests.Load())
	}
}

func TestVPNPinRestoreSkipsStaleAndRedundantSelections(t *testing.T) {
	var get, put atomic.Int32
	var now atomic.Value
	now.Store("A")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/proxies/VPN" {
			w.WriteHeader(404)
			return
		}
		if r.Method == "GET" {
			get.Add(1)
			fmt.Fprintf(w, `{"now":%q}`, now.Load().(string))
			return
		}
		if r.Method != "PUT" {
			w.WriteHeader(405)
			return
		}
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		put.Add(1)
		now.Store(body.Name)
		w.WriteHeader(204)
	}))
	defer srv.Close()
	snapshot := vpnSelectionFixture(t, srv)
	if err := restoreVPNPin(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}
	if get.Load() != 1 || put.Load() != 0 {
		t.Fatalf("redundant pin wrote to controller: get=%d put=%d", get.Load(), put.Load())
	}
	if err := VPNSelect("B"); err != nil {
		t.Fatal(err)
	}
	if err := restoreVPNPin(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}
	if get.Load() != 1 || put.Load() != 1 || now.Load() != "B" {
		t.Fatalf("old pin overwrote selection: get=%d put=%d now=%v", get.Load(), put.Load(), now.Load())
	}
	current := Load()
	now.Store("A")
	if err := restoreVPNPin(context.Background(), current); err != nil {
		t.Fatal(err)
	}
	if get.Load() != 2 || put.Load() != 2 || now.Load() != "B" {
		t.Fatalf("fresh pin not restored: get=%d put=%d now=%v", get.Load(), put.Load(), now.Load())
	}
	current.VPN.Enabled = false
	if err := save(current); err != nil {
		t.Fatal(err)
	}
	if err := restoreVPNPin(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}
	if get.Load() != 2 || put.Load() != 2 {
		t.Fatal("disabled VPN was contacted")
	}
}

func TestVPNPinRestoreTimeoutDoesNotRetryPut(t *testing.T) {
	var put atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `{"now":"B"}`)
			return
		}
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		put.Add(1)
		<-r.Context().Done()
	}))
	defer srv.Close()
	snapshot := vpnSelectionFixture(t, srv)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := restoreVPNPin(ctx, snapshot); err == nil {
		t.Fatal("unacknowledged PUT reported success")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("restore exceeded budget: %s", elapsed)
	}
	if put.Load() != 1 {
		t.Fatalf("timeout caused repeat PUT: %d", put.Load())
	}
	if got := Load(); got.VPN.ActiveName != "A" || !got.VPN.Enabled {
		t.Fatal("pin failure changed desired state")
	}
}

func TestVPNPinRestoreAndManualSelectionShareGate(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var writes atomic.Int32
	var now atomic.Value
	now.Store("B")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprintf(w, `{"now":%q}`, now.Load().(string))
			return
		}
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		if writes.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		now.Store(body.Name)
		w.WriteHeader(204)
	}))
	defer srv.Close()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	snapshot := vpnSelectionFixture(t, srv)
	pinDone := make(chan error, 1)
	go func() { pinDone <- restoreVPNPin(context.Background(), snapshot) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("pin PUT not started")
	}
	manualDone := make(chan error, 1)
	go func() { manualDone <- VPNSelect("B") }()
	select {
	case err := <-manualDone:
		t.Fatalf("manual request overtook pin: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if got := Load(); got.VPN.ActiveName != "A" {
		t.Fatal("manual selection persisted before acquiring gate")
	}
	if writes.Load() != 1 {
		t.Fatal("concurrent controller mutations")
	}
	close(release)
	select {
	case err := <-pinDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pin did not finish")
	}
	select {
	case err := <-manualDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("manual did not finish")
	}
	if got := Load(); got.VPN.ActiveName != "B" || now.Load() != "B" || writes.Load() != 2 {
		t.Fatalf("final selection=%s controller=%v writes=%d", got.VPN.ActiveName, now.Load(), writes.Load())
	}
}

func TestVPNSelectionCacheValidationDoesNotBlockOtherSettings(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	vpnSelectionFixture(t, srv)
	// Model the lock held by stageSub during external validation, without
	// launching Mihomo or any other executable.
	vpnMu.Lock()
	defer vpnMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- VPNSelectContext(ctx, "B") }()
	deadline := time.After(100 * time.Millisecond)
	for len(vpnSelectionGate) == 0 {
		select {
		case <-deadline:
			t.Fatal("selector did not acquire gate")
		case <-time.After(time.Millisecond):
		}
	}
	changed := make(chan error, 1)
	go func() { changed <- VPNSetAuto("12h") }()
	select {
	case err := <-changed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(150 * time.Millisecond):
		t.Fatal("cache validation blocked unrelated config write")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("selection: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cache lock ignored selection deadline")
	}
	if got := Load(); got.VPN.ActiveName != "A" || got.VPN.AutoUpdate != "12h" {
		t.Fatalf("cancelled selection modified config: %+v", got.VPN)
	}
	if requests.Load() != 0 {
		t.Fatal("unvalidated selection reached controller")
	}
}
