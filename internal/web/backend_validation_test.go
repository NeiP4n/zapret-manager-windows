package web

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestBackendSettingsAPIWriteFailure(t *testing.T) {
	oldBase := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	t.Cleanup(func() { app.Base = oldBase; app.ReloadSettings() })
	if _, err := app.UpdateChecked(func(s *app.Settings) {
		s.UIMode = "advanced"
		s.AutobestTime = "01:00"
		s.NightUpdTime = "04:40"
	}); err != nil {
		t.Fatal(err)
	}
	before := app.S()
	// Windows denies replacing a read-only destination. POSIX rename
	// instead checks the directory's permissions, so use a read-only
	// parent in this private, nonprivileged test fixture.
	settingsFile := app.P("state", "settings.json")
	rawBefore, err := os.ReadFile(settingsFile)
	if err != nil {
		t.Fatal(err)
	}
	blocked, mode, restore := settingsFile, os.FileMode(0444), os.FileMode(0644)
	if runtime.GOOS != "windows" {
		blocked, mode, restore = filepath.Dir(settingsFile), 0555, 0755
	}
	if err := os.Chmod(blocked, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := os.Chmod(blocked, restore); e != nil {
			t.Error(e)
		}
	})
	// Prove the fixture actually blocks the same atomic writer without
	// changing the original bytes, rather than silently accepting a
	// privileged test runner or the wrong platform permission semantics.
	if err := app.WriteFileAtomic(settingsFile, rawBefore); err == nil {
		t.Fatal("fixture did not block atomic settings replacement")
	}
	registerAll()
	for _, tc := range []struct {
		name string
		args Args
	}{
		{"ui_mode_set", Args{"mode": "simple"}},
		{"autobest_set", Args{"time": "05:00", "mode": "v"}},
		{"upd_set", Args{"time": "06:00", "check_h": "6", "night": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := routes[tc.name](context.Background(), tc.args)
			if err == nil || res != nil || !strings.Contains(err.Error(), "не удалось сохранить настройки") {
				t.Fatalf("result=%v error=%v", res, err)
			}
			if !reflect.DeepEqual(app.S(), before) {
				t.Fatal("failed API write changed cached settings")
			}
		})
	}
	app.ReloadSettings()
	if !reflect.DeepEqual(app.S(), before) {
		t.Fatal("failed API write changed persisted settings")
	}
	if rawAfter, err := os.ReadFile(settingsFile); err != nil || !bytes.Equal(rawAfter, rawBefore) {
		t.Fatalf("failed API write changed exact settings bytes: %v", err)
	}
}

func TestBackendVPNBucketsRejectMalformedBeforeJob(t *testing.T) {
	registerAll()
	for _, body := range []string{
		`{"buckets":{"vpn":"example.com"},"off":{"vpn":["example.com"]}}`,
		`{"buckets":{"vpn":"example.com"},"off":{"vpn":null}}`,
		`{"buckets":{"vpn":"example.com"},"off":{"VPN":null}}`,
		`{"buckets":{"vpn":"example.com"},"off":null}`,
		`{"buckets":{"vpn":"example.com"},"off":"example.com"}`,
		`{"buckets":null}`, `{}`,
	} {
		t.Run(body, func(t *testing.T) {
			var a Args
			if err := json.Unmarshal([]byte(body), &a); err != nil {
				t.Fatal(err)
			}
			// A validation failure must be synchronous: no routing job
			// may be scheduled and no settings may be written.
			res, err := routes["vpn_buckets"](context.Background(), a)
			if err == nil || res != nil {
				t.Fatalf("invalid request accepted: result=%v error=%v", res, err)
			}
		})
	}
}

func TestBackendVPNBucketsOptionalOffCompatibility(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"buckets":{"vpn":"example.com"}}`, ""},
		{`{"buckets":{"vpn":"example.com"},"off":{}}`, ""},
		{`{"buckets":{"vpn":"example.com"},"off":{"vpn":"example.com"}}`, "example.com"},
	} {
		var a Args
		if err := json.Unmarshal([]byte(tc.body), &a); err != nil {
			t.Fatal(err)
		}
		b, off, err := decodeVPNBuckets(a)
		if err != nil || b.VPN != "example.com" || off.VPN != tc.want {
			t.Fatalf("body=%s buckets=%+v off=%+v error=%v", tc.body, b, off, err)
		}
	}
}

func TestBackendRejectUnsafeProcessBeforeJob(t *testing.T) {
	for _, body := range []string{
		`{"buckets":{"vpn":"game,extra.exe"}}`,
		`{"buckets":{"direct":"game\tname.exe"}}`,
		`{"buckets":{"zapret":"game\u0000name.exe"}}`,
		`{"buckets":{"vpn":"game.exe"},"off":{"vpn":"game,extra.exe"}}`,
		`{"buckets":{"vpn":"game\rname.exe"}}`,
	} {
		t.Run(body, func(t *testing.T) {
			var a Args
			if err := json.Unmarshal([]byte(body), &a); err != nil {
				t.Fatal(err)
			}
			if _, _, err := decodeVPNBuckets(a); err == nil {
				t.Fatal("unsafe selector accepted before job")
			}
		})
	}
}

func TestBackendRejectUnsafeProcessRouteBeforeJob(t *testing.T) {
	registerAll()
	a := Args{"buckets": map[string]any{"vpn": "foo,bar.exe"}}
	res, err := routes["vpn_buckets"](context.Background(), a)
	if err == nil || res != nil || !strings.Contains(err.Error(), "PROCESS-NAME") {
		t.Fatalf("invalid request scheduled: result=%v error=%v", res, err)
	}
}

// Group markers and incomplete snapshots must fail synchronously, before
// scheduling a routing job. Never execute a valid mutation on a live PC.
func TestBackendGroupEditRejectsMalformedBeforeJob(t *testing.T) {
	registerAll()
	for _, body := range []string{
		`{"buckets":{},"off":{},"group_edit":{"kind":"delete","receipt":""}}`,
		`{"buckets":{"vpn":"","direct":"","zapret":""},"off":{"vpn":"","direct":"","zapret":""},"group_edit":{"kind":"delete","receipt":""}}`,
		`{"buckets":{"vpn":"","direct":"","zapret":""},"off":{"vpn":"","direct":"","zapret":""},"group_edit":{"kind":"restore","receipt":"forged"},"expected":{"buckets":{"vpn":"","direct":"","zapret":""},"off":{"vpn":"","direct":"","zapret":""}}}`,
		`{"buckets":{"vpn":"","direct":"","zapret":""},"off":{"vpn":"","direct":"","zapret":""},"group_edit":{"kind":"unknown","receipt":""}}`,
	} {
		var a Args
		if err := json.Unmarshal([]byte(body), &a); err != nil {
			t.Fatal(err)
		}
		res, err := routes["vpn_buckets"](context.Background(), a)
		if err == nil || res != nil {
			t.Fatalf("invalid group job scheduled: %v %v", res, err)
		}
	}
}
