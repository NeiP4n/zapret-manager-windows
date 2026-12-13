package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

func postAppearanceJobForTest(t *testing.T, cmd string, args map[string]string) map[string]any {
	t.Helper()
	registerAll()
	body, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, BaseURL()+"/api/"+cmd, bytes.NewReader(body))
	req.Header.Set("X-ZM", "1")
	req.AddCookie(&http.Cookie{Name: "zm_token", Value: Token()})
	rr := httptest.NewRecorder()
	Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("%s HTTP %d: %s", cmd, rr.Code, rr.Body.String())
	}
	var reply map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	if reply["job"] != cmd {
		t.Fatalf("%s did not accept job: %+v", cmd, reply)
	}
	return reply
}
func waitAppearanceTerminal(t *testing.T, name string) app.JobStatus {
	t.Helper()
	deadline := time.After(12 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		st := app.JobState(name)
		if st.Exists && !st.Running {
			return st
		}
		select {
		case <-deadline:
			t.Fatalf("job %s did not finish: %+v", name, st)
		case <-tick.C:
		}
	}
}
func TestAppearanceY05AcceptedJobsTerminalConflictBarrier(t *testing.T) {
	for _, name := range []string{"style_preset_apply", "backup_restore"} {
		t.Run(name, func(t *testing.T) {
			appearanceFixture(t)
			var backupFile string
			if name == "style_preset_apply" {
				if _, err := saveStylePreset("Test C"); err != nil {
					t.Fatal(err)
				}
			} else {
				info, err := app.CreateBackup("test accepted", false, "")
				if err != nil {
					t.Fatal(err)
				}
				backupFile = info.File
			}
			st, err := readAppearanceState()
			if err != nil {
				t.Fatal(err)
			}
			expected := strconv.FormatUint(st.Revision, 10)
			entered := make(chan struct{})
			release := make(chan struct{})
			old := appearanceWorkerBarrier
			appearanceWorkerBarrier = func(job string) {
				if job != name {
					return
				}
				close(entered)
				<-release
			}
			t.Cleanup(func() { appearanceWorkerBarrier = old })
			args := map[string]string{"expectedRevision": expected}
			if name == "style_preset_apply" {
				args["name"] = "Test C"
			} else {
				args["name"] = backupFile
			}
			postAppearanceJobForTest(t, name, args)
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				close(release)
				t.Fatal("worker did not hit deterministic barrier")
			}
			if err := setAppearanceTheme("light"); err != nil {
				close(release)
				t.Fatal(err)
			}
			current, err := appearanceSnapshot()
			if err != nil {
				close(release)
				t.Fatal(err)
			}
			close(release)
			terminal := waitAppearanceTerminal(t, name)
			if !terminal.Failed || terminal.Conflict == nil {
				t.Fatalf("accepted stale job lacked terminal Conflict: %+v", terminal)
			}
			for _, k := range []string{"revision", "theme", "skin", "active"} {
				if terminal.Conflict[k] != fmt.Sprint(current[k]) {
					t.Fatalf("terminal conflict mismatch %s: got=%q want=%v", k, terminal.Conflict[k], current[k])
				}
			}
			if app.S().Theme != "light" {
				t.Fatalf("stale worker mutated theme: %s", app.S().Theme)
			}
			after, err := readAppearanceState()
			if err != nil {
				t.Fatal(err)
			}
			if after.Revision != st.Revision+1 {
				t.Fatalf("stale worker modified revision: %d != %d+1", after.Revision, st.Revision)
			}
		})
	}
}
