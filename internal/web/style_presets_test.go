package web

// Тесты профилей стилей (1.2.0): снимок оформления (стиль + арт скина) в
// state\style_presets, round-trip применения, валидация имён. Пишут в
// app.Base, поэтому требуют ZM_BASE — как остальные stateful-тесты проекта.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestPresetSlug(t *testing.T) {
	cases := map[string]string{
		"Мой красный":   "moy-krasnyy",
		"ULTRAKILL Max": "ultrakill-max",
		"  Тьма  ":      "tma",
		"Ёлка №1":       "elka-1",
		"!!!":           "",
	}
	for in, want := range cases {
		if got := presetSlug(in); got != want {
			t.Fatalf("presetSlug(%q) = %q, ждали %q", in, got, want)
		}
	}
}

func TestStylePresetRoundTrip(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет в app.Base")
	}
	app.EnsureDirs()
	_ = os.RemoveAll(stylePresetsDir())
	setActiveStylePreset("")

	// Исходный вид: ULTRAKILL и два арта.
	sysinfoSetTheme(t, "ultrakill")
	bgA := []byte("fake-png-bg-A")
	portraitA := []byte("fake-jpg-portrait-A")
	if err := app.WriteFileAtomic(filepath.Join(skinDir("ultrakill"), "bg.png"), bgA); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteFileAtomic(filepath.Join(skinDir("ultrakill"), "portrait.jpg"), portraitA); err != nil {
		t.Fatal(err)
	}

	m, err := saveStylePreset("Тестовый стиль")
	if err != nil {
		t.Fatalf("saveStylePreset: %v", err)
	}
	if m.Theme != "ultrakill" || m.Skin != "ultrakill" || len(m.Files) != 2 {
		t.Fatalf("манифест не тот: %+v", m)
	}
	if activeStylePreset() != "Тестовый стиль" {
		t.Fatalf("после сохранения активный пресет не выставлен: %q", activeStylePreset())
	}
	// Файлы пресета — байт-в-байт копии артов, манифест на месте.
	dir := filepath.Join(stylePresetsDir(), presetSlug("Тестовый стиль"))
	if b, _ := os.ReadFile(filepath.Join(dir, "bg.png")); string(b) != string(bgA) {
		t.Fatal("bg.png в пресете отличается от исходного")
	}
	if !app.Exists(filepath.Join(dir, "manifest.json")) {
		t.Fatal("нет manifest.json")
	}
	// Пресет лежит в области бэкапа .zmb (state\...).
	if rel, _ := filepath.Rel(app.Base, dir); !strings.HasPrefix(filepath.ToSlash(rel), "state/") {
		t.Fatalf("пресет вне state/: %s", rel)
	}

	// Дубликат и битые имена отклоняются.
	if _, err := saveStylePreset("Тестовый стиль"); err == nil {
		t.Fatal("дубликат имени должен отклоняться")
	}
	for _, bad := range []string{"", "   ", "a/b", `a\b`, "..", strings.Repeat("д", 41), "!!!"} {
		if _, err := saveStylePreset(bad); err == nil {
			t.Fatalf("имя %q должно отклоняться", bad)
		}
	}

	// Портим текущий вид: другой арт фона, портрет удалён, стиль сменён.
	if err := app.WriteFileAtomic(filepath.Join(skinDir("ultrakill"), "bg.png"), []byte("corrupted")); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(slotFile("ultrakill", "portrait"))
	sysinfoSetTheme(t, "dark")
	clearActiveStylePreset()

	// Применяем — всё должно вернуться байт-в-байт.
	if err := applyStylePreset("Тестовый стиль"); err != nil {
		t.Fatalf("applyStylePreset: %v", err)
	}
	if b, _ := os.ReadFile(slotFile("ultrakill", "bg")); string(b) != string(bgA) {
		t.Fatal("фон после применения не восстановлен")
	}
	if b, _ := os.ReadFile(slotFile("ultrakill", "portrait")); string(b) != string(portraitA) {
		t.Fatal("портрет после применения не восстановлен")
	}
	if got := app.S().Theme; got != "ultrakill" {
		t.Fatalf("стиль после применения = %q, ждали ultrakill", got)
	}
	if activeStylePreset() != "Тестовый стиль" {
		t.Fatal("после применения активный пресет не выставлен")
	}

	// Пресет без скина (Claude): только стиль, без файлов.
	sysinfoSetTheme(t, "dark")
	m2, err := saveStylePreset("Тёмный Claude")
	if err != nil {
		t.Fatalf("saveStylePreset 2: %v", err)
	}
	if m2.Skin != "" || len(m2.Files) != 0 {
		t.Fatalf("пресет Claude не должен тащить арт: %+v", m2)
	}
	sysinfoSetTheme(t, "light")
	if err := applyStylePreset("Тёмный Claude"); err != nil {
		t.Fatalf("applyStylePreset 2: %v", err)
	}
	if got := app.S().Theme; got != "dark" {
		t.Fatalf("стиль после применения Claude-пресета = %q", got)
	}

	// Список видит оба, удаление чистит папку и пометку.
	if got := listStylePresets(); len(got) != 2 {
		t.Fatalf("в списке %d пресетов, ждали 2", len(got))
	}
	if err := deleteStylePreset("Тёмный Claude"); err != nil {
		t.Fatalf("deleteStylePreset: %v", err)
	}
	if app.Exists(filepath.Join(stylePresetsDir(), presetSlug("Тёмный Claude"))) {
		t.Fatal("папка пресета после удаления осталась")
	}
	if activeStylePreset() != "" {
		t.Fatal("пометка активного пресета после удаления не сброшена")
	}
	if err := deleteStylePreset("Нет такого"); err == nil {
		t.Fatal("удаление несуществующего пресета должно давать ошибку")
	}
	if err := deleteStylePreset("Тестовый стиль"); err != nil {
		t.Fatal(err)
	}
	sysinfoSetTheme(t, "auto")
}

func sysinfoSetTheme(t *testing.T, theme string) {
	t.Helper()
	app.Update(func(s *app.Settings) { s.Theme = theme })
	if got := app.S().Theme; got != theme {
		t.Fatalf("тема не выставилась: %q вместо %q", got, theme)
	}
}
