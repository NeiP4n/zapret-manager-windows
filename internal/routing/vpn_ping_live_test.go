package routing

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestVPNPingLivePublishesBeforeAllNodesFinish(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	release := make(chan struct{})
	slowStarted := make(chan struct{})
	fixture := strings.Replace(p1312Proxies, `"all":["node1"]`, `"all":["node1","node2"]`, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/proxies":
			fmt.Fprint(w, fixture)
		case "/proxies/node1/delay":
			fmt.Fprint(w, `{"delay":23}`)
		case "/proxies/node2/delay":
			close(slowStarted)
			select {
			case <-release:
				fmt.Fprint(w, `{"delay":80}`)
			case <-r.Context().Done():
			}
		default:
			http.NotFound(w, r)
		}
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
	go func() { done <- VPNPingLiveContext(context.Background()) }()
	select {
	case <-slowStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("slow probe did not start")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		results, _ := lastPing()
		if results["node1"] == 23 {
			if _, ok := results["node2"]; ok {
				t.Fatal("unfinished node was published")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fast result was not published independently")
		}
		time.Sleep(time.Millisecond * 10)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	results, _ := lastPing()
	if results["node2"] != 80 {
		t.Fatalf("slow result: %v", results)
	}
}
