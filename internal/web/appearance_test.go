package web

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

func fixtureArt(t *testing.T, ext string, n uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: n * 35, G: 255 - n*25, B: 80, A: 255})
	var b bytes.Buffer
	var err error
	if ext == ".jpg" {
		err = jpeg.Encode(&b, img, nil)
	} else {
		err = png.Encode(&b, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func appearanceFixture(t *testing.T) {
	t.Helper()
	oldBase := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	oldOps, oldSet, oldSetPalette := appearanceOps, appearanceSetTheme, appearanceSetPalette
	appearanceOps = app.FileOps{}
	appearanceSetTheme = app.SetThemeChecked
	appearanceSetPalette = app.SetThemeAppearanceChecked
	t.Cleanup(func() {
		appearanceOps = oldOps
		appearanceSetTheme = oldSet
		appearanceSetPalette = oldSetPalette
		app.Base = oldBase
		app.ReloadSettings()
	})
	if err := app.SetThemeChecked("ultrakill"); err != nil {
		t.Fatal(err)
	}
}
func writeFixture(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := app.WriteFileAtomic(p, b); err != nil {
		t.Fatal(err)
	}
}
func fileState(t *testing.T) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, root := range []string{app.P("state"), app.P("skins")} {
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		if err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(app.Base, p)
			if err != nil {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out[filepath.ToSlash(rel)] = b
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	return out
}
func assertState(t *testing.T, want map[string][]byte) {
	t.Helper()
	if got := fileState(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("file snapshot mismatch: got paths=%v want paths=%v", keysOf(got), keysOf(want))
	}
}
func keysOf(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
func writeOp(p string, b []byte, m fs.FileMode) error { return app.WriteFileAtomic(p, b) }

var injected = errors.New("injected I/O failure")

func presetFixture(t *testing.T) {
	t.Helper()
	appearanceFixture(t)
	writeFixture(t, filepath.Join(skinDir("ultrakill"), "bg.png"), fixtureArt(t, ".png", 1))
	writeFixture(t, filepath.Join(skinDir("ultrakill"), "portrait.jpg"), fixtureArt(t, ".jpg", 2))
	if _, err := saveStylePreset("Test C"); err != nil {
		t.Fatal(err)
	}
	// Different extension, different bytes, second slot absent.
	if err := mutateSlot("ultrakill", "bg", "bg.jpg", fixtureArt(t, ".jpg", 3)); err != nil {
		t.Fatal(err)
	}
	if err := mutateSlot("ultrakill", "portrait", "", nil); err != nil {
		t.Fatal(err)
	}
}

func TestAppearanceC31DeleteRefusal(t *testing.T) {
	presetFixture(t)
	before := fileState(t)
	n := 0
	appearanceOps.Remove = func(p string) error {
		if strings.Contains(p, "style_presets") {
			n++
			if n == 2 {
				return injected
			}
		}
		return os.Remove(p)
	}
	err := deleteStylePreset("Test C")
	if !errors.Is(err, injected) || n != 2 {
		t.Fatalf("want second delete refusal: %v, n=%d", err, n)
	}
	assertState(t, before)
	if _, _, err := findStylePreset("Test C"); err != nil {
		t.Fatal("old preset partially deleted", err)
	}
	appearanceOps = app.FileOps{}
	before = fileState(t)
	appearanceOps.Remove = func(p string) error {
		if filepath.Base(p) == "bg.jpg" {
			return injected
		}
		return os.Remove(p)
	}
	if err := applyStylePreset("Test C"); !errors.Is(err, injected) {
		t.Fatalf("required old-art deletion: %v", err)
	}
	assertState(t, before)
}

func TestAppearanceC32SecondSlotWriteFailure(t *testing.T) {
	presetFixture(t)
	before := fileState(t)
	firstWritten := false
	appearanceOps.Write = func(p string, b []byte, m fs.FileMode) error {
		if filepath.Base(p) == "bg.png" {
			firstWritten = true
		}
		if filepath.Base(p) == "portrait.jpg" {
			if !firstWritten {
				t.Fatal("failure not after first slot write")
			}
			return injected
		}
		return writeOp(p, b, m)
	}
	if err := applyStylePreset("Test C"); !errors.Is(err, injected) {
		t.Fatalf("want injected failure: %v", err)
	}
	assertState(t, before)
}

func TestAppearanceC33MarkerAndThemeFailure(t *testing.T) {
	presetFixture(t)
	before := fileState(t)
	appearanceOps.Write = func(p string, b []byte, m fs.FileMode) error {
		if p == appearanceMarkerPath() {
			return injected
		}
		return writeOp(p, b, m)
	}
	if err := applyStylePreset("Test C"); !errors.Is(err, injected) {
		t.Fatalf("marker/revision error: %v", err)
	}
	assertState(t, before)
	appearanceOps = app.FileOps{}
	if err := setAppearanceTheme("light"); err != nil {
		t.Fatal(err)
	}
	before = fileState(t)
	appearanceSetPalette = func(theme string, palette app.ThemePalette) error {
		app.Update(func(st *app.Settings) { st.Port = 17777 })
		return injected
	}
	if err := applyStylePreset("Test C"); !errors.Is(err, injected) {
		t.Fatalf("theme error: %v", err)
	}
	if app.S().Theme != "light" || app.S().Port != 17777 {
		t.Fatalf("unrelated update lost: %+v", app.S())
	}
	got := fileState(t)
	delete(before, "state/settings.json")
	delete(got, "state/settings.json")
	if !reflect.DeepEqual(got, before) {
		t.Fatal("files or marker not restored after theme write failure")
	}
	app.ReloadSettings()
	if app.S().Theme != "light" || app.S().Port != 17777 {
		t.Fatal("disk settings do not match")
	}
}

func TestAppearanceC34RollbackRecoveryRequired(t *testing.T) {
	presetFixture(t)
	before := fileState(t)
	appearanceOps.Write = func(p string, b []byte, m fs.FileMode) error {
		// Fail the second replacement, then the restoration of deleted bg.jpg.
		if filepath.Base(p) == "portrait.jpg" || filepath.Base(p) == "bg.jpg" {
			return injected
		}
		return writeOp(p, b, m)
	}
	err := applyStylePreset("Test C")
	var recovery *app.RecoveryRequiredError
	if !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("want RecoveryRequired + material: %v", err)
	}
	// Rollback failure now returns the independently verified recovery FILE.
	// Keep the full metadata and pre-image assertions below.
	if filepath.Dir(recovery.RecoveryPath) != app.P("appearance-recovery-failsafe") {
		t.Fatalf("RecoveryRequired returned an unverified directory: %s", recovery.RecoveryPath)
	}
	raw, err := os.ReadFile(recovery.RecoveryPath)
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Appearance *app.AppearanceSnapshot
		Files      []struct {
			Path   string
			Exists bool
			Data   []byte
		}
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Appearance == nil || snap.Appearance.Theme != "ultrakill" || snap.Appearance.Skin != "ultrakill" {
		t.Fatalf("recovery metadata missing: %+v", snap.Appearance)
	}
	var prior stylePresetState
	if err := json.Unmarshal(before["state/style_presets.json"], &prior); err != nil {
		t.Fatal(err)
	}
	if snap.Appearance.Active != prior.Active || snap.Appearance.Revision != prior.Revision {
		t.Fatal("recovery lost marker/revision")
	}
	files := map[string]bool{}
	for _, f := range snap.Files {
		files[f.Path] = true
		b, ok := before[f.Path]
		if f.Exists != ok || !bytes.Equal(f.Data, b) {
			t.Fatalf("recovery entry differs: %s", f.Path)
		}
	}
	for _, p := range []string{"skins/ultrakill/bg.jpg", "skins/ultrakill/bg.png", "skins/ultrakill/portrait.jpg", "state/style_presets.json"} {
		if !files[p] {
			t.Fatalf("recovery omits %s", p)
		}
	}
	if app.S().Theme != "ultrakill" {
		t.Fatal("theme changed despite failed rollback")
	}
}

func TestAppearanceC34ConcurrentWriterCannotLoseUpdate(t *testing.T) {
	presetFixture(t)
	before, _ := readAppearanceState()
	entered, release, done1, done2 := make(chan struct{}), make(chan struct{}), make(chan error, 1), make(chan error, 1)
	appearanceOps.Write = func(p string, b []byte, m fs.FileMode) error {
		if filepath.Base(p) == "bg.png" {
			close(entered)
			<-release
			return injected
		}
		return writeOp(p, b, m)
	}
	go func() { done1 <- applyStylePreset("Test C") }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first writer did not enter")
	}
	go func() { done2 <- setAppearanceTheme("dark") }()
	select {
	case err := <-done2:
		close(release)
		<-done1
		t.Fatalf("second writer escaped lock: %v", err)
	case <-time.After(80 * time.Millisecond):
	}
	close(release)
	if err := <-done1; !errors.Is(err, injected) {
		t.Fatalf("first writer: %v", err)
	}
	if err := <-done2; err != nil {
		t.Fatalf("second writer: %v", err)
	}
	after, err := readAppearanceState()
	if err != nil || after.Revision != before.Revision+1 || after.Active != "" || app.S().Theme != "dark" {
		t.Fatalf("lost update: %+v %v", after, err)
	}
}

func TestAppearanceManifestPreflight(t *testing.T) {
	for _, which := range []string{"missing", "corrupt", "traversal", "foreign-slot", "extension", "owner", "duplicate-key", "null"} {
		t.Run(which, func(t *testing.T) {
			presetFixture(t)
			dir := filepath.Join(stylePresetsDir(), presetSlug("Test C"))
			mp := filepath.Join(dir, "manifest.json")
			switch which {
			case "missing":
				if err := os.Remove(filepath.Join(dir, "portrait.jpg")); err != nil {
					t.Fatal(err)
				}
			case "corrupt":
				writeFixture(t, filepath.Join(dir, "portrait.jpg"), []byte("not jpeg"))
			default:
				m, err := readPresetManifest(dir)
				if err != nil {
					t.Fatal(err)
				}
				switch which {
				case "traversal":
					m.Files["bg"] = "../bg.png"
				case "foreign-slot":
					m.Files["bg"] = "portrait.jpg"
				case "extension":
					m.Files["bg"] = "bg.exe"
				case "owner":
					m.Skin = "other"
				}
				b, _ := json.Marshal(m)
				if which == "duplicate-key" {
					b = []byte(strings.Replace(string(b), `"bg":"bg.png"`, `"bg":"bg.png","bg":"bg.jpg"`, 1))
				}
				if which == "null" {
					b = []byte(strings.Replace(string(b), `"bg":"bg.png"`, `"bg":null`, 1))
				}
				writeFixture(t, mp, b)
			}
			before := fileState(t)
			if err := applyStylePreset("Test C"); err == nil {
				t.Fatal("accepted malformed preset")
			}
			assertState(t, before)
		})
	}
}

func zipFixture(t *testing.T, entries [][2][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	manifest, _ := z.Create("manifest.json")
	fmt.Fprint(manifest, `{"format":"zm-backup","ver":1,"name":"fixture","created":1}`)
	for _, e := range entries {
		w, err := z.Create(string(e[0]))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(e[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
func ze(p string, b []byte) [2][]byte { return [2][]byte{[]byte(p), b} }
func TestAppearanceBackupImportValidation(t *testing.T) {
	appearanceFixture(t)
	before := fileState(t)
	prefix := "state/style_presets/test-c/"
	valid := []byte(`{"name":"Test C","theme":"ultrakill","skin":"ultrakill","created":1,"files":{"bg":"bg.png"}}`)
	img := fixtureArt(t, ".png", 1)
	cases := map[string][][2][]byte{
		"missing":             {ze(prefix+"manifest.json", valid)},
		"corrupt":             {ze(prefix+"manifest.json", valid), ze(prefix+"bg.png", []byte("bad"))},
		"unowned":             {ze(prefix+"manifest.json", valid), ze(prefix+"bg.png", img), ze(prefix+"other.png", img)},
		"wrong-dir":           {ze("state/style_presets/other/manifest.json", valid), ze("state/style_presets/other/bg.png", img)},
		"wrong-name":          {ze(prefix+"manifest.json", bytes.ReplaceAll(valid, []byte("bg.png"), []byte("../bg.png"))), ze(prefix+"bg.png", img)},
		"duplicate-entry":     {ze(prefix+"manifest.json", valid), ze(prefix+"bg.png", img), ze(prefix+"bg.png", img)},
		"case-collision":      {ze(prefix+"manifest.json", valid), ze(prefix+"bg.png", img), ze(prefix+"BG.PNG", img)},
		"directory-collision": {ze(prefix+"manifest.json", valid), ze(prefix+"bg.png", img), ze(prefix+"bg.png/x", img)},
		"traversal":           {ze(prefix+"../evil.png", img)},
		"windows-ads":         {ze(prefix+"bg.png:evil", img)},
		"repeat-manifest":     {ze("manifest.json", []byte("{}"))},
	}
	for n, es := range cases {
		t.Run(n, func(t *testing.T) {
			bk, err := app.ParseBackup(zipFixture(t, es))
			if err == nil {
				_, _, _, err = validateBackupAppearance(bk)
			}
			if err == nil {
				t.Fatal("accepted malformed backup")
			}
			assertState(t, before)
		})
	}
	bk, err := app.ParseBackup(zipFixture(t, [][2][]byte{ze(prefix+"manifest.json", valid), ze(prefix+"bg.png", img)}))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := validateBackupAppearance(bk); err != nil {
		t.Fatalf("valid backup refused: %v", err)
	}
}

func TestAppearanceBackupRestoreRollbackAndRevision(t *testing.T) {
	presetFixture(t)
	if err := setAppearanceTheme("light"); err != nil {
		t.Fatal(err)
	}
	before := fileState(t)
	prev, err := readAppearanceState()
	if err != nil {
		t.Fatal(err)
	}
	prefix := "state/style_presets/new-c/"
	bk, err := app.ParseBackup(zipFixtureComplete(t, [][2][]byte{
		ze("state/settings.json", []byte(`{"theme":"auto","port":18888}`)),
		ze("state/style_presets.json", []byte(`{"active":"New C","revision":99}`)),
		ze(prefix+"manifest.json", []byte(`{"name":"New C","theme":"auto","created":2}`)),
	}))
	if err != nil {
		t.Fatal(err)
	}
	prepare := func() (map[string][]byte, error) { return prepareBackupAppearance(bk) }
	deleted, written := 0, 0
	ops := app.FileOps{
		Write: func(p string, b []byte, m fs.FileMode) error {
			written++
			return writeOp(p, b, m)
		},
		Remove: func(p string) error {
			if strings.Contains(p, "test-c") {
				deleted++
				if deleted == 2 {
					if written == 0 {
						t.Fatal("restore had not written before deletion")
					}
					return injected
				}
			}
			return os.Remove(p)
		},
	}
	if err := bk.RestoreAppearance(prepare, ops); !errors.Is(err, injected) || deleted < 2 {
		t.Fatalf("restore deletion failure: %v, deleted=%d", err, deleted)
	}
	assertState(t, before)
	if app.S().Theme != "light" {
		t.Fatal("settings cache changed on failed restore")
	}
	app.ReloadSettings()
	if app.S().Theme != "light" {
		t.Fatal("settings disk changed on failed restore")
	}
	if err := bk.RestoreAppearance(prepare, app.FileOps{}); err != nil {
		t.Fatal(err)
	}
	st, err := readAppearanceState()
	if err != nil || st.Active != "New C" || st.Revision != prev.Revision+1 {
		t.Fatalf("imported marker/revision: %+v %v", st, err)
	}
	if app.S().Theme != "auto" || app.S().Port != 18888 {
		t.Fatalf("restored settings: %+v", app.S())
	}
	after := fileState(t)
	for path, b := range before {
		if strings.HasPrefix(path, "skins/") && !bytes.Equal(after[path], b) {
			t.Fatalf("live art changed in settings restore: %s", path)
		}
	}
	if _, _, err := findStylePreset("Test C"); err == nil {
		t.Fatal("old preset retained")
	}
	if _, _, err := findStylePreset("New C"); err != nil {
		t.Fatal(err)
	}
	if _, err := saveStylePreset("Test C"); err != nil {
		t.Fatalf("cannot reuse removed preset name: %v", err)
	}
}

func TestAppearanceArtBatchRollback(t *testing.T) {
	presetFixture(t)
	before := fileState(t)
	appearanceOps.Write = func(p string, b []byte, m fs.FileMode) error {
		if p == appearanceMarkerPath() {
			return injected
		}
		return writeOp(p, b, m)
	}
	art := []preparedArt{
		{slot: "bg", name: "bg.png", data: fixtureArt(t, ".png", 4)},
		{slot: "portrait", name: "portrait.jpg", data: fixtureArt(t, ".jpg", 5)},
	}
	if n, err := commitArtBatch("ultrakill", art); n != 0 || !errors.Is(err, injected) {
		t.Fatalf("art batch reported success: %d %v", n, err)
	}
	assertState(t, before)
}

func TestAppearanceThemeRealFilesystemFailure(t *testing.T) {
	appearanceFixture(t)
	markerBefore, err := os.ReadFile(appearanceMarkerPath())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	wasAbsent := os.IsNotExist(err)
	settings := app.P("state", "settings.json")
	if err := os.Remove(settings); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(settings, 0700); err != nil {
		t.Fatal(err)
	}
	if err := setAppearanceTheme("light"); err == nil {
		t.Fatal("theme write reported success")
	}
	if app.S().Theme != "ultrakill" {
		t.Fatal("failed write changed cached theme")
	}
	got, err := os.ReadFile(appearanceMarkerPath())
	if wasAbsent {
		if !os.IsNotExist(err) {
			t.Fatalf("absent marker was not restored: %v", err)
		}
	} else if err != nil || !bytes.Equal(got, markerBefore) {
		t.Fatal("marker/revision not restored")
	}
}

// zipFixtureComplete constructs a v2 archive that explicitly authorizes
// removal of omitted files. Legacy v1 fixtures must remain overlay-only.
func zipFixtureComplete(t *testing.T, entries [][2][]byte) []byte {
	t.Helper()
	members := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		digest := sha256.Sum256(entry[1])
		members = append(members, map[string]any{"path": string(entry[0]), "size": len(entry[1]), "sha256": fmt.Sprintf("%x", digest)})
	}
	manifest := map[string]any{"format": "zm-backup", "ver": 2, "files": len(entries), "entries": members}
	mb, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(mb); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		w, err = zw.Create(string(entry[0]))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(entry[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
