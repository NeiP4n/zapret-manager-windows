package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Package 1.3.16: a clean install (no user files under skins\) must
// still serve the ULTRAKILL background — the shipped builtin — and
// skin_list must report the slot as present, or the UI never asks
// for the picture. A user's own file keeps priority over the builtin.

func TestBuiltinBgServedOnCleanInstall(t *testing.T) {
	if app.Exists(filepath.Join(skinDir("ultrakill"), "bg.jpg")) ||
		app.Exists(filepath.Join(skinDir("ultrakill"), "bg.png")) ||
		app.Exists(filepath.Join(skinDir("ultrakill"), "bg.webp")) ||
		app.Exists(filepath.Join(skinDir("ultrakill"), "bg.gif")) {
		t.Skip("в ZM_BASE есть пользовательский bg — тест требует чистую базу")
	}
	b, ok := builtinSlotArt("ultrakill", "bg")
	if !ok || len(b) < 10000 {
		t.Fatalf("builtin bg: ok=%v len=%d", ok, len(b))
	}
	if !bytes.HasPrefix(b, []byte{0xFF, 0xD8}) {
		t.Fatal("builtin bg is not a JPEG")
	}
	if !slotArtPresent("ultrakill", "bg") {
		t.Fatal("slotArtPresent(bg) = false on a clean install")
	}
	if slotArtPresent("ultrakill", "portrait") {
		t.Fatal("portrait has no builtin — must stay absent")
	}
	rec := httptest.NewRecorder()
	skinHandler(rec, httptest.NewRequest(http.MethodGet, "/skin/ultrakill/bg", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handler = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !bytes.Equal(rec.Body.Bytes(), b) {
		t.Fatal("handler did not serve the builtin bytes")
	}
}

func TestBuiltinBgYieldsToUserFile(t *testing.T) {
	mine := []byte("\xFF\xD8user-art")
	p := filepath.Join(skinDir("ultrakill"), "bg.jpg")
	if err := app.WriteFileAtomic(p, mine); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(p)
	rec := httptest.NewRecorder()
	skinHandler(rec, httptest.NewRequest(http.MethodGet, "/skin/ultrakill/bg", nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), mine) {
		t.Fatalf("user file must win: code=%d body=%q", rec.Code, rec.Body.Bytes())
	}
}
