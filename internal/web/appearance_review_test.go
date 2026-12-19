package web

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func findReviewSnapshot(t *testing.T) string {
	t.Helper()
	ents, err := os.ReadDir(app.P("tmp"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range ents {
		if strings.HasPrefix(ent.Name(), "appearance-recovery-") {
			path := filepath.Join(app.P("tmp"), ent.Name(), "snapshot.json")
			if _, err := os.ReadFile(path); err != nil {
				t.Fatal(err)
			}
			return filepath.Dir(path)
		}
	}
	t.Fatal("no recovery snapshot while mandatory reapply pending")
	return ""
}
func reviewRestoreBackup(t *testing.T) (*app.Backup, map[string][]byte) {
	t.Helper()
	appearanceFixture(t)
	if err := app.WriteFileAtomic(app.P("state", "old.json"), []byte("original")); err != nil {
		t.Fatal(err)
	}
	info, err := app.CreateBackup("Y01", false, "")
	if err != nil {
		t.Fatal(err)
	}
	bk, err := app.ReadStoredBackup(info.File)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.SetThemeChecked("light"); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteFileAtomic(app.P("state", "new.json"), []byte("keep-me")); err != nil {
		t.Fatal(err)
	}
	return bk, fileState(t)
}
func TestAppearanceY01ReapplyFailureRestoresFilesAndRuntime(t *testing.T) {
	bk, before := reviewRestoreBackup(t)
	var snapshot string
	applied, compensated := 0, 0
	err := bk.RestoreAppearanceChecked(func() (map[string][]byte, error) { return nil, nil }, app.FileOps{}, func() error {
		applied++
		snapshot = findReviewSnapshot(t)
		if app.S().Theme != "ultrakill" {
			t.Fatalf("new config not present during mandatory reapply: %q", app.S().Theme)
		}
		return injected
	}, func() error {
		compensated++
		if app.S().Theme != "light" {
			t.Fatalf("rollback not finished before previous runtime reapply")
		}
		if b, e := os.ReadFile(app.P("state", "new.json")); e != nil || string(b) != "keep-me" {
			t.Fatalf("pre-restore file missing during compensation: %q %v", b, e)
		}
		return nil
	})
	if !errors.Is(err, injected) || applied != 1 || compensated != 1 {
		t.Fatalf("postapply failure not rolled back: %v applied=%d undo=%d", err, applied, compensated)
	}
	assertState(t, before)
	if _, err := os.Stat(snapshot); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("successful compensation leaked snapshot: %v", err)
	}
}
func TestAppearanceY01FailedCompensatingReapplyRequiresRecovery(t *testing.T) {
	bk, before := reviewRestoreBackup(t)
	err := bk.RestoreAppearanceChecked(func() (map[string][]byte, error) { return nil, nil }, app.FileOps{}, func() error { return injected }, func() error { return fmt.Errorf("old-runtime reapply failed") })
	var recovery *app.RecoveryRequiredError
	if !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("failed compensating reapply must be RecoveryRequired: %v", err)
	}
	if filepath.Dir(recovery.RecoveryPath) != app.P("appearance-recovery-failsafe") {
		t.Fatalf("compensating failure returned an unchecked recovery parent: %s", recovery.RecoveryPath)
	}
	snapshot, readErr := os.ReadFile(recovery.RecoveryPath)
	if readErr != nil || !bytes.Contains(snapshot, []byte("new.json")) {
		t.Fatalf("compensating failure lost original recovery contents: %v", readErr)
	}
	assertState(t, before)
}
func TestAppearanceY01SuccessKeepsSnapshotUntilReapply(t *testing.T) {
	bk, _ := reviewRestoreBackup(t)
	var snap string
	if err := bk.RestoreAppearanceChecked(func() (map[string][]byte, error) { return nil, nil }, app.FileOps{}, func() error {
		snap = findReviewSnapshot(t)
		return nil
	}, func() error { t.Fatal("compensation called on success"); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(snap); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("recovery snapshot removed before completed commit? %v", err)
	}
	if app.S().Theme != "ultrakill" {
		t.Fatal("new settings not committed")
	}
}
func TestAppearanceY04RejectWebPWithoutDestroyingLegacy(t *testing.T) {
	appearanceFixture(t)
	webp := []byte("RIFF\x14\x00\x00\x00WEBPVP8 \x08\x00\x00\x00abcdefg")
	if err := app.WriteFileAtomic(filepath.Join(skinDir("ultrakill"), "bg.webp"), webp); err != nil {
		t.Fatal(err)
	}
	before := fileState(t)
	if err := validateSlotImage("bg.webp", webp); err == nil {
		t.Fatal("unsupported WebP accepted without decoding")
	}
	if err := mutateSlot("ultrakill", "bg", "bg.webp", webp); err == nil {
		t.Fatal("unsupported WebP slot write accepted")
	}
	assertState(t, before)
	if slotFile("ultrakill", "bg") == "" {
		t.Fatal("legacy WebP art was removed")
	}
}
func TestAppearanceY05CompetingExpectedRevision(t *testing.T) {
	appearanceFixture(t)
	st, err := readAppearanceState()
	if err != nil {
		t.Fatal(err)
	}
	expected := strconv.FormatUint(st.Revision, 10)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, theme := range []string{"light", "dark"} {
		wg.Add(1)
		go func(theme string) { defer wg.Done(); errs <- setAppearanceThemeExpected(theme, expected) }(theme)
	}
	wg.Wait()
	close(errs)
	successes, conflicts := 0, 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		var conflict *AppearanceConflict
		if !errors.As(err, &conflict) {
			t.Fatalf("unexpected error: %v", err)
		}
		conflicts++
		if conflict.Current.Revision != st.Revision+1 || conflict.Current.Theme != app.S().Theme {
			t.Fatalf("Conflict snapshot stale: %+v", conflict.Current)
		}
	}
	after, err := readAppearanceState()
	if err != nil || successes != 1 || conflicts != 1 || after.Revision != st.Revision+1 {
		t.Fatalf("lost update: s=%d c=%d marker=%+v %v", successes, conflicts, after, err)
	}
	before := fileState(t)
	if err := appearancePrecheck(""); err == nil {
		t.Fatal("missing expectedRevision accepted")
	}
	assertState(t, before)
}
func TestAppearanceY05ConflictHTTPHasCurrentSnapshot(t *testing.T) {
	appearanceFixture(t)
	if err := setAppearanceTheme("light"); err != nil {
		t.Fatal(err)
	}
	st, err := readAppearanceState()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/ui_theme_set", Port()), bytes.NewBufferString("{\"theme\":\"dark\",\"expectedRevision\":\"0\"}"))
	req.Header.Set("X-ZM", "1")
	req.AddCookie(&http.Cookie{Name: "zm_token", Value: Token()})
	rec := httptest.NewRecorder()
	Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "\"conflict\"") || !strings.Contains(rec.Body.String(), strconv.FormatUint(st.Revision, 10)) {
		t.Fatalf("conflict response missing server snapshot: %s", rec.Body.String())
	}
	if app.S().Theme != "light" {
		t.Fatal("stale HTTP changed theme")
	}
}

func TestAppearanceY02LegacyPartialArchivePreservesAppearance(t *testing.T) {
	appearanceFixture(t)
	if _, err := saveStylePreset("Keep Style"); err != nil {
		t.Fatal(err)
	}
	before, err := readAppearanceState()
	if err != nil {
		t.Fatal(err)
	}
	manPath := filepath.Join(stylePresetsDir(), presetSlug("Keep Style"), "manifest.json")
	original, err := os.ReadFile(manPath)
	if err != nil {
		t.Fatal(err)
	}
	bk, err := app.ParseBackup(zipFixture(t, [][2][]byte{
		ze("state/other.json", []byte("{\"hello\":true}")),
	}))
	if err != nil || bk.Complete() {
		t.Fatalf("expected legacy partial archive: %v", err)
	}
	if err := bk.RestoreAppearanceChecked(func() (map[string][]byte, error) { return prepareBackupAppearance(bk) }, app.FileOps{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	after, err := readAppearanceState()
	if err != nil {
		t.Fatal(err)
	}
	if after.Active != before.Active || after.Revision != before.Revision+1 {
		t.Fatalf("legacy backup cleared active marker: before=%+v after=%+v", before, after)
	}
	if app.S().Theme != "ultrakill" {
		t.Fatalf("legacy partial backup changed theme: %s", app.S().Theme)
	}
	b, err := os.ReadFile(manPath)
	if err != nil || !bytes.Equal(b, original) {
		t.Fatalf("legacy backup removed old preset manifest: %v", err)
	}
}
