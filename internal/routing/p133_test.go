package routing

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Package 1.3.3 regression tests: the list cache (two applies = one request
// per URL), the stamp discipline, the ListSrc overlay onto the re-read
// config, force suppression, and the applyPins budget behaviour.

func p133Base(t *testing.T) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
}

func countingServer(t *testing.T, hits *atomic.Int32, marker func()) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if marker != nil {
			marker()
		}
		fmt.Fprint(w, "example.com\nexample.org\n")
	}))
}

// Two non-force passes over the same section URL must produce exactly one
// HTTP request; changing the URL re-downloads. A force pass re-fetches the
// enabled catalogs (proven here with a catalog entry: its item's list is
// then fetched from the catalog URL). NOTE: a force pass over plain section
// URLs does NOT re-download them — the section loop's cache check ignores
// force (the entry config's ListSrc already matches). That asymmetry is
// pre-existing UpdateLists behaviour, unchanged by 1.3.3 and recorded in
// DECISIONS; the brief's "two applies = one request" contract is the
// non-force discipline asserted here.
func TestUpdateListsCacheDiscipline(t *testing.T) {
	p133Base(t)
	var hits atomic.Int32
	srv := countingServer(t, &hits, nil)
	defer srv.Close()

	sec := Section{ID: "s1", Name: "Тест", Enabled: true, Mode: "links", ListURLs: srv.URL + "/list.txt"}
	if err := save(Config{Sections: []Section{sec}, CtrlPort: 19097, Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := UpdateLists(ctx, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("after first pass hits = %d, want 1", got)
	}
	if err := UpdateLists(ctx, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("after cached pass hits = %d, want 1 (cache hit expected)", got)
	}
	sec.ListURLs = srv.URL + "/other.txt"
	if err := save(Config{Sections: []Section{sec}, CtrlPort: 19097, Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateLists(ctx, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("after URL change hits = %d, want 2", got)
	}
}

func TestUpdateListsReportsOnlyEffectiveChanges(t *testing.T) {
	p133Base(t)
	// Each run must begin without a previously downloaded byte-identical
	// list or ListSrc state. Preserve the package's existing fixture paths.
	oldBase, oldTools, oldKV := app.Base, app.ToolsDir, kv
	app.Base = t.TempDir()
	app.ToolsDir = app.P("tools")
	kv = app.NewKV("routing")
	t.Cleanup(func() { app.Base, app.ToolsDir, kv = oldBase, oldTools, oldKV })
	var hits atomic.Int32
	srv := countingServer(t, &hits, nil)
	defer srv.Close()
	sec := Section{ID: "changed", Name: "Изменения", Enabled: true, Mode: "links", ListURLs: srv.URL + "/list.txt"}
	if err := save(Config{Sections: []Section{sec}, CtrlPort: 19097, Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	changed, err := updateLists(context.Background(), nil, false)
	if err != nil || !changed {
		t.Fatalf("first refresh changed=%v err=%v", changed, err)
	}
	changed, err = updateLists(context.Background(), nil, true)
	if err != nil || changed {
		t.Fatalf("identical scheduled refresh changed=%v err=%v", changed, err)
	}
	if err := save(Config{CtrlPort: 19097, Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	changed, err = updateLists(context.Background(), nil, true)
	if err != nil || changed {
		t.Fatalf("empty scheduled refresh changed=%v err=%v", changed, err)
	}
}

// A force pass re-fetches enabled catalogs: the catalog JSON is requested
// again and the item's list is downloaded from the catalog-provided URL.
func TestUpdateListsForceRefetchesCatalog(t *testing.T) {
	p133Base(t)
	var catHits, listHits atomic.Int32
	mux := http.NewServeMux()
	var base string
	mux.HandleFunc("/cat.json", func(w http.ResponseWriter, r *http.Request) {
		catHits.Add(1)
		fmt.Fprintf(w, `[{"id":"svc133","title":"Каталог133","domains":%q}]`, base+"/svc.txt")
	})
	mux.HandleFunc("/svc.txt", func(w http.ResponseWriter, r *http.Request) {
		listHits.Add(1)
		fmt.Fprint(w, "example.com\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	base = srv.URL

	cat := Catalog{ID: "cat133", Title: "Тест-каталог", URL: srv.URL + "/cat.json", Enabled: true}
	sec := Section{ID: "s7", Name: "Каталог", Enabled: true, Mode: "links", Services: []string{"u_cat133_svc133"}}
	if err := save(Config{Sections: []Section{sec}, Catalogs: []Catalog{cat}, CtrlPort: 19097, Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := UpdateLists(ctx, nil, true); err != nil {
		t.Fatal(err)
	}
	if catHits.Load() != 1 || listHits.Load() != 1 {
		t.Fatalf("first force pass: catalog hits %d, list hits %d, want 1/1", catHits.Load(), listHits.Load())
	}
	if err := UpdateLists(ctx, nil, true); err != nil {
		t.Fatal(err)
	}
	if catHits.Load() != 2 {
		t.Fatalf("second force pass must re-fetch the catalog: hits %d", catHits.Load())
	}
	if listHits.Load() != 2 {
		t.Fatalf("force pass must re-download the catalog item list: hits %d", listHits.Load())
	}
}

// Stamp discipline: a fully cached pass moves no stamp; a successful force
// pass moves both; a failed force pass moves only ListsTryAt.
func TestUpdateListsStamps(t *testing.T) {
	p133Base(t)
	var hits atomic.Int32
	srv := countingServer(t, &hits, nil)
	defer srv.Close()

	sec := Section{ID: "s2", Name: "Штампы", Enabled: true, Mode: "links", ListURLs: srv.URL + "/a.txt"}
	if err := save(Config{Sections: []Section{sec}, CtrlPort: 19097, Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := UpdateLists(ctx, nil, false); err != nil {
		t.Fatal(err)
	}
	c1 := Load()
	if c1.ListsAt == 0 {
		t.Fatal("first download pass must set ListsAt")
	}
	if c1.ListsTryAt != 0 {
		t.Fatalf("non-force pass moved ListsTryAt: %d", c1.ListsTryAt)
	}
	if err := UpdateLists(ctx, nil, false); err != nil {
		t.Fatal(err)
	}
	c2 := Load()
	if c2.ListsAt != c1.ListsAt || c2.ListsTryAt != c1.ListsTryAt {
		t.Fatalf("fully cached pass moved stamps: At %d→%d Try %d→%d", c1.ListsAt, c2.ListsAt, c1.ListsTryAt, c2.ListsTryAt)
	}
	if err := UpdateLists(ctx, nil, true); err != nil {
		t.Fatal(err)
	}
	c3 := Load()
	if c3.ListsTryAt == 0 || c3.ListsAt < c1.ListsAt {
		t.Fatalf("force pass stamps: At=%d Try=%d", c3.ListsAt, c3.ListsTryAt)
	}

	// Failed force pass: unreachable host, existing file stays, only Try moves.
	// Try is rewound first so the move is observable within one wall second.
	sec.ListURLs = "http://127.0.0.1:1/dead.txt"
	oldTry := time.Now().Unix() - 3600
	if err := save(Config{Sections: []Section{sec}, CtrlPort: 19097, Secret: "x",
		ListsAt: c3.ListsAt, ListsTryAt: oldTry, ListSrc: c3.ListSrc}); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(rulesDir(), "s2_ext0.txt")
	before, _ := os.ReadFile(dst)
	_ = UpdateLists(ctx, nil, true) // error expected (failed downloads are reported)
	c4 := Load()
	if c4.ListsAt != c3.ListsAt {
		t.Fatalf("failed force pass moved ListsAt: %d → %d", c3.ListsAt, c4.ListsAt)
	}
	if c4.ListsTryAt <= oldTry {
		t.Fatalf("failed force pass must move ListsTryAt: %d → %d", oldTry, c4.ListsTryAt)
	}
	after, _ := os.ReadFile(dst)
	if string(before) != string(after) {
		t.Fatal("failed download overwrote the existing list file")
	}
}

// M1: a config field written by someone else DURING the download phase must
// survive UpdateLists' final save (ListSrc overlays the re-read config).
func TestUpdateListsOverlayKeepsConcurrentChange(t *testing.T) {
	p133Base(t)
	var hits atomic.Int32
	marked := false
	srv := countingServer(t, &hits, func() {
		if marked {
			return
		}
		marked = true
		c := Load()
		c.Exclude = "marker-133"
		_ = save(c)
	})
	defer srv.Close()

	sec := Section{ID: "s3", Name: "Оверлей", Enabled: true, Mode: "links", ListURLs: srv.URL + "/m.txt"}
	if err := save(Config{Sections: []Section{sec}, CtrlPort: 19097, Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateLists(context.Background(), nil, false); err != nil {
		t.Fatal(err)
	}
	c := Load()
	if c.Exclude != "marker-133" {
		t.Fatalf("concurrent change lost: Exclude = %q", c.Exclude)
	}
	if c.ListSrc["s3_ext0"] != srv.URL+"/m.txt" {
		t.Fatalf("ListSrc not recorded: %v", c.ListSrc)
	}
}

func TestForceSuppressedTable(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		name string
		c    Config
		want bool
	}{
		{"no try yet", Config{ListsAt: 100}, false},
		{"try older than success", Config{ListsAt: 200, ListsTryAt: 100}, false},
		{"fresh failed try", Config{ListsAt: 100, ListsTryAt: now.Unix() - 600}, true},
		{"stale failed try", Config{ListsAt: 100, ListsTryAt: now.Unix() - 7200}, false},
	}
	for _, tc := range cases {
		if got := forceSuppressed(tc.c, now); got != tc.want {
			t.Errorf("%s: forceSuppressed = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// applyPins with a controller that answers /version after ~0.5 s: the
// section pin lands (PUT /proxies/<group>).
func TestApplyPinsLateController(t *testing.T) {
	p133Base(t)
	var versionHits atomic.Int32
	pinned := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			if versionHits.Add(1) <= 2 { // ~0.5 s of "not ready" (poll is 250 ms)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `{"version":"test"}`)
			return
		}
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/") {
			select {
			case pinned <- r.URL.Path:
			default:
			}
			fmt.Fprint(w, `{}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	if err := save(Config{CtrlPort: port, Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	sec := Section{ID: "s9", Name: "Пины", Enabled: true, Mode: "links", Pinned: "node-a"}
	c := Config{CtrlPort: port, Secret: "x", Sections: []Section{sec}}
	done := make(chan struct{})
	go func() { applyPins(c); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("applyPins did not return")
	}
	select {
	case p := <-pinned:
		if !strings.Contains(p, "/proxies/") {
			t.Fatalf("unexpected pin path %q", p)
		}
	default:
		t.Fatal("no pin was applied")
	}
}

// applyPins with a controller that never answers: returns around the
// (shrunk) budget and does not fail anything.
func TestApplyPinsSilentControllerBudget(t *testing.T) {
	p133Base(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	old := pinsBudget
	pinsBudget = 800 * time.Millisecond
	defer func() { pinsBudget = old }()
	sec := Section{ID: "s8", Name: "Пины", Enabled: true, Mode: "links", Pinned: "node-a"}
	c := Config{CtrlPort: port, Secret: "x", Sections: []Section{sec}}
	start := time.Now()
	applyPins(c)
	if el := time.Since(start); el > 5*time.Second {
		t.Fatalf("applyPins took %v with an 800 ms budget", el)
	}
}
