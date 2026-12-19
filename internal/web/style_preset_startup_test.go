package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/zapretmanager/zmwin/internal/app"
	"os"
	"path/filepath"
	"testing"
)

func setFixtureStartup(t *testing.T, data []byte) {
	t.Helper()
	v := ""
	if len(data) != 0 {
		v = "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	}
	if err := setStartupImage(v, ""); err != nil {
		t.Fatal(err)
	}
}
func readFixtureStartup(t *testing.T) []byte {
	t.Helper()
	ext := currentStartupImageExtension()
	if ext == "" {
		return nil
	}
	b, err := os.ReadFile(startupImagePath(ext))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestStylePresetStartupWallpaperRoundtrip(t *testing.T) {
	appearanceFixture(t)
	a := fixtureArt(t, ".png", 1)
	b := fixtureArt(t, ".png", 2)
	setFixtureStartup(t, a)
	saved, err := saveStylePreset("with startup")
	if err != nil {
		t.Fatal(err)
	}
	if !saved.StartupSnapshot || saved.StartupFile != "startup.png" || stylePresetFileCount(saved) != len(saved.Files)+1 {
		t.Fatalf("startup snapshot omitted: %+v", saved)
	}
	setFixtureStartup(t, nil)
	noImage, err := saveStylePreset("without startup")
	if err != nil {
		t.Fatal(err)
	}
	if !noImage.StartupSnapshot || noImage.StartupFile != "" {
		t.Fatalf("explicit empty snapshot lost: %+v", noImage)
	}
	setFixtureStartup(t, b)
	if err = applyStylePreset("with startup"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFixtureStartup(t), a) {
		t.Fatal("did not restore saved startup image")
	}
	if err = applyStylePreset("without startup"); err != nil {
		t.Fatal(err)
	}
	if got := readFixtureStartup(t); got != nil {
		t.Fatal("explicit empty profile did not clear startup image")
	}
}
func TestStylePresetLegacyPreservesCurrentStartup(t *testing.T) {
	appearanceFixture(t)
	m, err := saveStylePreset("legacy")
	if err != nil {
		t.Fatal(err)
	}
	m.StartupSnapshot = false
	j, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(stylePresetsDir(), presetSlug(m.Name), "manifest.json"), j, 0600); err != nil {
		t.Fatal(err)
	}
	image := fixtureArt(t, ".png", 3)
	setFixtureStartup(t, image)
	if err = applyStylePreset("legacy"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFixtureStartup(t), image) {
		t.Fatal("legacy profile changed live startup wallpaper")
	}
}
func TestStylePresetRejectsCorruptStartupBeforeChangingLiveFiles(t *testing.T) {
	appearanceFixture(t)
	setFixtureStartup(t, fixtureArt(t, ".png", 1))
	m, err := saveStylePreset("corrupt wallpaper")
	if err != nil {
		t.Fatal(err)
	}
	asset := filepath.Join(stylePresetsDir(), presetSlug(m.Name), m.StartupFile)
	if err = os.WriteFile(asset, []byte("not an image"), 0600); err != nil {
		t.Fatal(err)
	}
	image := fixtureArt(t, ".png", 4)
	setFixtureStartup(t, image)
	rev := appearanceRevision()
	if err = applyStylePreset(m.Name); err == nil {
		t.Fatal("accepted corrupt startup asset")
	}
	if !bytes.Equal(readFixtureStartup(t), image) || appearanceRevision() != rev {
		t.Fatal("failed apply changed live state")
	}
}
func TestStylePresetStartupManifestRequiresExactOwnedName(t *testing.T) {
	appearanceFixture(t)
	m, err := saveStylePreset("strict schema")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		name     string
		snapshot bool
	}{
		{"../startup.png", true}, {"startup.mp4", true}, {"Startup.png", true}, {"startup.png", false},
	} {
		c := m
		c.StartupSnapshot = x.snapshot
		c.StartupFile = x.name
		j, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = decodePresetManifest(presetSlug(c.Name), j); err == nil {
			t.Fatalf("accepted malformed startup field: %+v", x)
		}
	}
}

func TestStylePresetStartupBackupValidationAndRestore(t *testing.T) {
	appearanceFixture(t)
	image := fixtureArt(t, ".png", 5)
	manifest := []byte(`{"name":"From backup","theme":"dark","created":2,"startup_snapshot":true,"startup_file":"startup.png"}`)
	prefix := "state/style_presets/" + presetSlug("From backup") + "/"
	for _, tc := range []struct {
		name string
		file []byte
		want bool
	}{
		{"valid", image, true}, {"missing", nil, false}, {"corrupt", []byte("bad"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := [][2][]byte{ze(prefix+"manifest.json", manifest)}
			if tc.file != nil {
				entries = append(entries, ze(prefix+"startup.png", tc.file))
			}
			bk, err := app.ParseBackup(zipFixtureComplete(t, entries))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, _, err = validateBackupAppearance(bk); (err == nil) != tc.want {
				t.Fatalf("validation result: %v", err)
			}
			if !tc.want {
				return
			}
			if err = bk.RestoreAppearanceChecked(func() (map[string][]byte, error) { return prepareBackupAppearance(bk) }, app.FileOps{}, nil, nil); err != nil {
				t.Fatal(err)
			}
			if err = applyStylePreset("From backup"); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(readFixtureStartup(t), image) {
				t.Fatal("restored archive lost startup asset")
			}
		})
	}
}

func TestStylePresetStartupRollsBackOnPaletteCommitFailure(t *testing.T) {
	appearanceFixture(t)
	setFixtureStartup(t, fixtureArt(t, ".png", 1))
	if _, err := saveStylePreset("startup rollback"); err != nil {
		t.Fatal(err)
	}
	before := fixtureArt(t, ".png", 6)
	setFixtureStartup(t, before)
	rev := appearanceRevision()
	appearanceSetPalette = func(string, app.ThemePalette) error { return errors.New("injected fixture settings write fail") }
	if err := applyStylePreset("startup rollback"); err == nil {
		t.Fatal("expected palette commit failure")
	}
	if !bytes.Equal(readFixtureStartup(t), before) || appearanceRevision() != rev {
		t.Fatal("startup image or revision not rolled back")
	}
}
