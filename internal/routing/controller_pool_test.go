package routing

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestControllerReusesConnections(t *testing.T) {
	p1312Base(t)
	var connections atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("{}")) }))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()
	if err := save(Config{CtrlPort: srv.Listener.Addr().(*net.TCPAddr).Port, Secret: "test"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		var out map[string]any
		if err := doCtrl(context.Background(), time.Second, "GET", "/version", nil, &out); err != nil {
			t.Fatal(err)
		}
	}
	if n := connections.Load(); n != 1 {
		t.Fatalf("expected one reused connection, got %d", n)
	}
}
