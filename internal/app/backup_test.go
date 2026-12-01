package app

// Тесты резервной копии настроек (П11). Пишут в app.Base, поэтому требуют
// ZM_BASE — как и остальные stateful-тесты проекта.

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func needBase(t *testing.T) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет в app.Base")
	}
	EnsureDirs()
}

func TestBackupRoundTrip(t *testing.T) {
	needBase(t)
	// Исходное состояние: настройки, стратегия, туннель и токен (не настройки!).
	Update(func(s *Settings) { s.Theme = "dark" })
	if err := WriteText(P("state", "strategy.txt"), "body-v1\n"); err != nil {
		t.Fatal(err)
	}
	if err := WriteText(P("awg", "tun1.conf"), "[Interface]\nPrivateKey=AAA\n"); err != nil {
		t.Fatal(err)
	}
	if err := WriteText(P("state", "token"), "secret-token"); err != nil {
		t.Fatal(err)
	}

	info, err := CreateBackup("Тестовая", false, "")
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	bk, err := ReadStoredBackup(info.File)
	if err != nil {
		t.Fatalf("ReadStoredBackup: %v", err)
	}
	files := bk.Files()
	for _, want := range []string{"state/settings.json", "state/strategy.txt", "awg/tun1.conf"} {
		found := false
		for _, f := range files {
			if f == want {
				found = true
			}
			if f == "state/token" {
				t.Fatal("токен панели попал в резервную копию")
			}
		}
		if !found {
			t.Fatalf("в копии нет %s (есть: %v)", want, files)
		}
	}

	// Меняем текущее состояние по всем четырём сценариям различий.
	Update(func(s *Settings) { s.Theme = "light" })                            // changed: settings.json
	if err := WriteText(P("state", "strategy.txt"), "body-v2\n"); err != nil { // changed
		t.Fatal(err)
	}
	_ = os.Remove(P("awg", "tun1.conf"))                              // new при восстановлении
	if err := WriteText(P("state", "extra.json"), "{}"); err != nil { // removed при восстановлении
		t.Fatal(err)
	}

	diff := map[string]string{}
	for _, d := range bk.Diff() {
		diff[d.Path] = d.Status
	}
	for path, want := range map[string]string{
		"state/settings.json": "changed",
		"state/strategy.txt":  "changed",
		"awg/tun1.conf":       "new",
		"state/extra.json":    "removed",
	} {
		if diff[path] != want {
			t.Fatalf("diff %s = %q, ожидалось %q (весь diff: %v)", path, diff[path], want, diff)
		}
	}

	if err := bk.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	ReloadSettings()
	if got := S().Theme; got != "dark" {
		t.Fatalf("тема после восстановления = %q, ожидалась dark", got)
	}
	if got := ReadText(P("state", "strategy.txt")); got != "body-v1\n" {
		t.Fatalf("стратегия после восстановления = %q", got)
	}
	if !Exists(P("awg", "tun1.conf")) {
		t.Fatal("туннель не восстановлен")
	}
	if Exists(P("state", "extra.json")) {
		t.Fatal("лишний файл не удалён при восстановлении")
	}
	if got := ReadText(P("state", "token")); got != "secret-token" {
		t.Fatalf("токен пострадал при восстановлении: %q", got)
	}
}

func makeZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseBackupRejects(t *testing.T) {
	man := `{"format":"zm-backup","ver":1,"app":"1.1.0","created":1,"name":"x","files":1}`
	for name, data := range map[string][]byte{
		"не zip":        []byte("просто текст"),
		"без манифеста": makeZip(t, map[string]string{"state/settings.json": "{}"}),
		"чужой формат":  makeZip(t, map[string]string{"manifest.json": `{"format":"other"}`, "state/settings.json": "{}"}),
		"выход за базу": makeZip(t, map[string]string{"manifest.json": man, "../evil.txt": "x"}),
		"токен в копии": makeZip(t, map[string]string{"manifest.json": man, "state/token": "x"}),
		"посторонний":   makeZip(t, map[string]string{"manifest.json": man, "bin/evil.exe": "x"}),
	} {
		if _, err := ParseBackup(data); err == nil {
			t.Fatalf("%s: ParseBackup не отклонил архив", name)
		}
	}
	// А корректный минимальный архив принимается.
	bk, err := ParseBackup(makeZip(t, map[string]string{"manifest.json": man, "state/settings.json": "{}"}))
	if err != nil {
		t.Fatalf("корректный архив отклонён: %v", err)
	}
	if bk.Info.Name != "x" || len(bk.Files()) != 1 {
		t.Fatalf("неожиданное содержимое: %+v %v", bk.Info, bk.Files())
	}
}

func TestAutoBackupPrune(t *testing.T) {
	needBase(t)
	Update(func(s *Settings) { s.Theme = "auto" }) // чтобы было что копировать
	for i := 0; i < keepAutoBackups+2; i++ {
		if err := AutoBackup("тест прунинга"); err != nil {
			t.Fatalf("AutoBackup %d: %v", i, err)
		}
	}
	autos := 0
	for _, b := range ListBackups() {
		if b.Auto {
			autos++
		}
	}
	if autos != keepAutoBackups {
		t.Fatalf("автобэкапов осталось %d, ожидалось %d", autos, keepAutoBackups)
	}
	// Имя файла проходит валидацию на чтение/удаление.
	for _, b := range ListBackups() {
		if !validBackupFile(b.File) {
			t.Fatalf("имя файла копии не проходит валидацию: %q", b.File)
		}
		if _, err := ExportBackup(b.File); err != nil {
			t.Fatalf("ExportBackup %s: %v", b.File, err)
		}
	}
	if err := DeleteBackup(filepath.Join("..", "x.zmb")); err == nil {
		t.Fatal("DeleteBackup принял путь с выходом за папку")
	}
	foundAuto := false
	for _, b := range ListBackups() {
		if b.Auto && strings.HasPrefix(b.Name, "Автобэкап") {
			foundAuto = true
		}
	}
	if !foundAuto {
		t.Fatal("автобэкапы не помечены именем «Автобэкап: …»")
	}
}
