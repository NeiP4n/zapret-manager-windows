//go:build astra_browser

package web

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Only expose the local diagnostic and its own status to the headless test.
// No installation, OS handlers or production identity are available here.
func TestASTRABrowser(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Fatal("requires temporary ZM_BASE")
	}
	registerAll()
	ui, err := fs.Sub(uiFS, "ui")
	if err != nil {
		t.Fatal(err)
	}
	var starts, polls atomic.Int32
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(ui)))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("X-ZM") != "1" {
			http.Error(w, "denied", 403)
			return
		}
		var a Args
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&a) != nil {
			http.Error(w, "bad input", 400)
			return
		}
		name := r.URL.Path[len("/api/"):]
		switch name {
		case "astra_check":
			starts.Add(1)
		case "log_tail", "job_status":
			if a.S("job") != "astra_check" {
				http.Error(w, "unknown job", 400)
				return
			}
			polls.Add(1)
		default:
			http.NotFound(w, r)
			return
		}
		result, err := routes[name](r.Context(), a)
		if err != nil {
			writeJSON(w, 200, M{"error": err.Error()})
			return
		}
		writeJSON(w, 200, result)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "node", "scripts/test-astra-browser.mjs")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "ZM_BROWSER_TEST_ORIGIN="+server.URL)
	b, err := cmd.CombinedOutput()
	t.Logf("%s", b)
	if err != nil {
		t.Fatal(err)
	}
	st := app.JobState("astra_check")
	if starts.Load() != 1 || polls.Load() == 0 || !st.Exists || st.Running || st.Failed {
		t.Fatalf("unexpected result: starts %d, polls %d, state %+v", starts.Load(), polls.Load(), st)
	}
}
