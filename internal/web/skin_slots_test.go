package web

// Тесты обобщённой декларации слотов скинов (1.2.0): реестр skinDecls —
// единственный источник правды о слотах; пресеты, загрузка и сервер
// строятся из него. Главный сценарий — фиктивный скин со СВОИМ набором
// слотов проходит round-trip пресета без единой строчки нового кода:
// это критерий того, что хардкода слотов не осталось.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Порядок и подписи слотов ULTRAKILL — видимый контракт страницы артов:
// декларация обязана повторять прежние подписи и порядок один в один.
func TestUltrakillDeclContract(t *testing.T) {
	wantIDs := []string{"bg", "portrait", "logo", "header", "rank_d", "rank_c", "rank_b", "rank_a", "rank_s", "rank_ss", "rank_sss", "rank_ultrakill"}
	wantLabels := []string{"Фон", "Портрет (боковая панель)", "Логотип", "Шапка", "Ранг D", "Ранг C", "Ранг B", "Ранг A", "Ранг S", "Ранг SS", "Ранг SSS", "Ранг ULTRAKILL"}
	got := slotIDs("ultrakill")
	if len(got) != len(wantIDs) {
		t.Fatalf("слотов ultrakill %d, ждали %d", len(got), len(wantIDs))
	}
	for i := range wantIDs {
		if got[i] != wantIDs[i] {
			t.Fatalf("слот %d = %q, ждали %q (порядок декларации = порядок карточек)", i, got[i], wantIDs[i])
		}
		s, ok := slotDecl("ultrakill", wantIDs[i])
		if !ok || s.Label != wantLabels[i] {
			t.Fatalf("подпись слота %s = %q, ждали %q", wantIDs[i], s.Label, wantLabels[i])
		}
	}
	if d, ok := skinDecl("ultrakill"); !ok || d.SteamAppID != "1229490" || d.Theme != "ultrakill" {
		t.Fatalf("декларация ultrakill не та: %+v", d)
	}
	if skinForTheme("ultrakill") != "ultrakill" || skinForTheme("dark") != "" {
		t.Fatal("skinForTheme должен строиться из деклараций")
	}
	if !themeKnown("ultrakill") || !themeKnown("dark") || themeKnown("неттакой") {
		t.Fatal("themeKnown: встроенные стили + стили из деклараций, и ничего лишнего")
	}
	if slotOK("ultrakill", "bg") != true || slotOK("ultrakill", "неттакого") || slotOK("нетскина", "bg") {
		t.Fatal("slotOK должен отвечать строго по декларации")
	}
}

// Фиктивный скин со своим набором слотов: ни одного id из набора
// ULTRAKILL, плюс чужой файл слота, которого в декларации нет.
func TestFictitiousSkinPresetRoundTrip(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет в app.Base")
	}
	app.EnsureDirs()
	_ = os.RemoveAll(stylePresetsDir())
	setActiveStylePreset("")

	decl := SkinDecl{
		ID: "testskin", Name: "TESTSKIN", Theme: "testtheme",
		Formats: skinImageFormats,
		Slots: []SkinSlotDecl{
			{ID: "hero", Label: "Герой", Kind: "background"},
			{ID: "badge", Label: "Значок", Kind: "emblem"},
		},
	}
	skinDecls = append(skinDecls, decl)
	defer func() { skinDecls = skinDecls[:len(skinDecls)-1] }()

	if !slotOK("testskin", "hero") || slotOK("testskin", "bg") {
		t.Fatal("slotOK фиктивного скина должен видеть только его объявленные слоты")
	}

	// Арт фиктивного скина + посторонний файл слота вне декларации.
	sysinfoSetTheme(t, "testtheme")
	heroA := fixtureArt(t, ".png", 3)
	badgeA := fixtureArt(t, ".jpg", 4)
	for name, b := range map[string][]byte{"hero.png": heroA, "badge.jpg": badgeA, "bg.png": []byte("stray")} {
		if err := app.WriteFileAtomic(filepath.Join(skinDir("testskin"), name), b); err != nil {
			t.Fatal(err)
		}
	}

	m, err := saveStylePreset("Фиктивный стиль")
	if err != nil {
		t.Fatalf("saveStylePreset: %v", err)
	}
	if m.Skin != "testskin" || len(m.Files) != 2 {
		t.Fatalf("пресет фиктивного скина должен захватить ровно его 2 объявленных слота: %+v", m)
	}
	if _, ok := m.Files["hero"]; !ok {
		t.Fatal("в манифесте нет hero")
	}
	if _, ok := m.Files["badge"]; !ok {
		t.Fatal("в манифесте нет badge")
	}
	if _, ok := m.Files["bg"]; ok {
		t.Fatal("пресет захватил слот bg, которого у фиктивного скина не объявлено")
	}

	// Портим арт и применяем — объявленные слоты возвращаются байт-в-байт.
	if err := app.WriteFileAtomic(filepath.Join(skinDir("testskin"), "hero.png"), []byte("corrupted")); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(slotFile("testskin", "badge"))
	if err := applyStylePreset("Фиктивный стиль"); err != nil {
		t.Fatalf("applyStylePreset: %v", err)
	}
	if b, _ := os.ReadFile(slotFile("testskin", "hero")); string(b) != string(heroA) {
		t.Fatal("hero после применения не восстановлен")
	}
	if b, _ := os.ReadFile(slotFile("testskin", "badge")); string(b) != string(badgeA) {
		t.Fatal("badge после применения не восстановлен")
	}
	if activeStylePreset() != "Фиктивный стиль" {
		t.Fatal("пометка активного пресета не выставлена")
	}

	if err := deleteStylePreset("Фиктивный стиль"); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(skinDir("testskin"))
	sysinfoSetTheme(t, "auto")
}
