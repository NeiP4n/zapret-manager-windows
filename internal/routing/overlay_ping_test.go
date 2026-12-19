package routing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOverlayRejectsDeadAndStaleHistory(t *testing.T) {
	p1312Base(t)
	for _, tc := range []struct {
		alive bool
		stamp time.Time
		want  int
	}{
		{false, time.Now(), 0}, {true, time.Now().Add(-time.Hour), 0}, {true, time.Now(), 37},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/proxies/VPN":
				json.NewEncoder(w).Encode(map[string]any{"now": "node"})
			case "/proxies/node":
				json.NewEncoder(w).Encode(map[string]any{"alive": tc.alive, "history": []any{map[string]any{"delay": 37, "time": tc.stamp.Format(time.RFC3339Nano)}}})
			default:
				http.NotFound(w, r)
			}
		}))
		if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "test"}); err != nil {
			srv.Close()
			t.Fatal(err)
		}
		got := overlayVPNNodeDelay(context.Background())
		srv.Close()
		if got != tc.want {
			t.Fatalf("alive=%v stamp=%v got %d want %d", tc.alive, tc.stamp, got, tc.want)
		}
	}
}
