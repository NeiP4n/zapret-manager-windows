package web

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestRandomAppearanceCompactRevision(t *testing.T) {
	appearanceFixture(t)
	registerAll()
	snap, err := appearanceSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	expected := snap["revision"].(string)
	write := func(revision string, palette app.ThemePalette) (any, error) {
		b, err := json.Marshal(map[string]any{"theme": "dark", "palette": palette, "expectedRevision": revision})
		if err != nil {
			t.Fatal(err)
		}
		var a Args
		if err := json.Unmarshal(b, &a); err != nil {
			t.Fatal(err)
		}
		return routes["ui_appearance_set"](context.Background(), a)
	}
	palette := app.ThemePalette{Background: "#202020", Panel: "#303030", Sidebar: "#151515", Text: "#eeeeee", Muted: "#bbbbbb", Accent: "#98b9ef", Border: "#555555", Radius: 12, Backdrop: "gradient", Font: "system", SidebarPosition: "left", Compact: true}
	result, err := write(expected, palette)
	if err != nil {
		t.Fatal(err)
	}
	current := result.(M)["appearance"].(M)
	revision := current["revision"].(string)
	if revision == expected || !reflect.DeepEqual(current["palette"], palette) {
		t.Fatalf("unexpected snapshot: %#v", current)
	}
	app.ReloadSettings()
	if got := app.S(); got.Theme != "dark" || !reflect.DeepEqual(got.ThemePalette, palette) {
		t.Fatalf("not persisted: %#v", got.ThemePalette)
	}
	stale := palette
	stale.Compact = false
	stale.Accent = "#abcdef"
	_, err = write(expected, stale)
	var conflict *AppearanceConflict
	if !errors.As(err, &conflict) || !reflect.DeepEqual(conflict.Current.Palette, palette) {
		t.Fatalf("stale write not rejected with current palette: %v", err)
	}
	if !reflect.DeepEqual(app.S().ThemePalette, palette) {
		t.Fatal("stale request changed settings")
	}
	if _, err := write(revision, stale); err != nil {
		t.Fatal(err)
	}
	app.ReloadSettings()
	if got := app.S().ThemePalette; !reflect.DeepEqual(got, stale) || got.Compact {
		t.Fatalf("compact off not persisted: %#v", got)
	}
}

func TestRandomAppearanceCompactRollback(t *testing.T) {
	appearanceFixture(t)
	snap, err := appearanceSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	old := app.S().ThemePalette
	appearanceSetPalette = func(string, app.ThemePalette) error { return errors.New("injected write failure") }
	if err := setAppearanceExpected("dark", app.ThemePalette{Compact: true, Accent: "#123456"}, snap["revision"].(string)); err == nil {
		t.Fatal("write unexpectedly succeeded")
	}
	got, err := appearanceSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got["revision"] != snap["revision"] || !reflect.DeepEqual(app.S().ThemePalette, old) {
		t.Fatal("failed transaction published compact or advanced revision")
	}
}
