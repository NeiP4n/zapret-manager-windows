package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// WEB risks: panic in any handler is recovered by guard, not only API.
func TestGuardRecoversPanic(t *testing.T) {
	h := guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = strings.TrimPrefix(BaseURL(), "http://")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("code=%d want 500", rec.Code)
	}
}

func TestGuardRejectsForeignHost(t *testing.T) {
	h := guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "evil.example"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("code=%d want 403", rec.Code)
	}
}

// Same-route mutations serialize; polling routes do not block.
func TestLockRouteSerializesSameName(t *testing.T) {
	unlock := lockRoute("web_risks_probe")
	done := make(chan struct{})
	go func() { u := lockRoute("web_risks_probe"); u(); close(done) }()
	select {
	case <-done:
		t.Fatal("second lock acquired while first held")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("second lock never acquired")
	}
	u := lockRoute("status") // must not block
	u()
}

func TestPendingBackupPruneCapAndTTL(t *testing.T) {
	pendMu.Lock()
	old := pend
	pend = map[string]pendEntry{}
	pendMu.Unlock()
	t.Cleanup(func() { pendMu.Lock(); pend = old; pendMu.Unlock() })
	now := time.Now()
	pendMu.Lock()
	pend["stale"] = pendEntry{path: filepath.Join(t.TempDir(), "stale.zmb"), at: now.Add(-time.Hour)}
	for i := 0; i < maxPendingBackups; i++ {
		pend[string(rune('a'+i))] = pendEntry{path: filepath.Join(t.TempDir(), "x.zmb"), at: now.Add(time.Duration(i) * time.Second)}
	}
	prunePendingLocked(now)
	n := len(pend)
	_, staleOK := pend["stale"]
	pendMu.Unlock()
	if staleOK {
		t.Fatal("expired pending backup kept")
	}
	if n >= maxPendingBackups {
		t.Fatalf("pending=%d, cap room not made", n)
	}
}

func TestValidateUpdateExeRejectsGarbage(t *testing.T) {
	if err := validateUpdateExe(bytes.Repeat([]byte("MZ"), 1<<20)); err == nil {
		t.Fatal("MZ garbage accepted")
	}
	if err := validateUpdateExe([]byte("MZ")); err == nil {
		t.Fatal("tiny file accepted")
	}
}

func TestValidateUpdateExeAcceptsRealPE(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	b, err := os.ReadFile(self)
	if err != nil || len(b) < 1<<20 {
		t.Skip("test binary too small/unreadable")
	}
	if err := validateUpdateExe(b); err != nil {
		t.Fatalf("real PE rejected: %v", err)
	}
}

func TestRollbackExeSwap(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "ZapretManager.exe")
	if err := os.WriteFile(dst, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst+".old", []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := rollbackExeSwap(dst); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(dst)
	if string(b) != "old" {
		t.Fatalf("dst=%q want old", b)
	}
	b, _ = os.ReadFile(dst + ".failed")
	if string(b) != "new" {
		t.Fatalf("failed=%q want new", b)
	}
}
