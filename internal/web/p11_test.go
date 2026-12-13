package web

// Тесты платформы П11: заметки «Что нового» из Atom-ленты, расписание
// проверок/ночных обновлений и сквозной сценарий резервной копии через API.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestParseAtomNotes(t *testing.T) {
	atom := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><title>v1.2.0</title><content type="html">&lt;h2&gt;Новое&lt;/h2&gt;&lt;ul&gt;&lt;li&gt;Первая строка&lt;/li&gt;&lt;li&gt;Вторая &amp;amp; важная&lt;/li&gt;&lt;/ul&gt;</content></entry>
  <entry><title>v1.1.0</title><content type="html">&lt;p&gt;Старый релиз&lt;/p&gt;</content></entry>
</feed>`
	got := parseAtomNotes([]byte(atom), "1.2.0")
	if !strings.Contains(got, "Первая строка") || !strings.Contains(got, "Вторая & важная") {
		t.Fatalf("заметки не извлеклись: %q", got)
	}
	if strings.Contains(got, "<") || strings.Contains(got, "Старый релиз") {
		t.Fatalf("заметки содержат теги или чужой релиз: %q", got)
	}
	if parseAtomNotes([]byte(atom), "9.9.9") != "" {
		t.Fatal("для несуществующей версии заметки должны быть пустыми")
	}
	if parseAtomNotes([]byte("не xml"), "1.2.0") != "" {
		t.Fatal("битый XML должен давать пустые заметки")
	}
}

func TestSchedDue(t *testing.T) {
	now := time.Date(2026, 12, 1, 4, 40, 0, 0, time.Local)
	if checkDue(0, now.Add(-100*time.Hour), now) {
		t.Fatal("checkDue при 0 часов должен быть false (только вручную)")
	}
	if !checkDue(6, now.Add(-6*time.Hour), now) {
		t.Fatal("checkDue: 6 часов прошло — пора")
	}
	if checkDue(6, now.Add(-5*time.Hour), now) {
		t.Fatal("checkDue: 5 часов — ещё рано")
	}
	if !nightDue("04:40", "2026-11-30", now) {
		t.Fatal("nightDue: время совпало и сегодня ещё не запускалось")
	}
	if nightDue("04:40", "2026-12-01", now) {
		t.Fatal("nightDue: сегодня уже запускалось")
	}
	if nightDue("04:41", "", now) || nightDue("", "", now) {
		t.Fatal("nightDue: чужое/пустое время")
	}
}

func waitJob(t *testing.T, srv *httptest.Server, tok, name string) map[string]any {
	t.Helper()
	// 90 s, not 10: on Windows the jobs do real component stop/restart
	// (PowerShell/sc.exe budgets run to 15–30 s each).
	for i := 0; i < 900; i++ {
		_, out := post(t, srv, tok, "job_status", `{"job":"`+name+`"}`, true)
		if running, _ := out["running"].(bool); !running {
			if failed, _ := out["failed"].(bool); failed {
				t.Fatalf("job %s завершился с ошибкой: %v", name, out["error"])
			}
			return out
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("job %s не завершился за 90 с", name)
	return nil
}

func TestBackupFlowViaAPI(t *testing.T) {
	srv, tok := setupPanel(t)
	// The API flow uses an isolated fixture; Y01 tests cover real reapply failures.
	oldReapply := requiredBackupReapply
	requiredBackupReapply = func(_ *app.Job) error { return nil }
	t.Cleanup(func() { requiredBackupReapply = oldReapply })

	// Создать копию.
	_, out := post(t, srv, tok, "backup_create", `{"name":"API-тест"}`, true)
	file, _ := out["file"].(string)
	if file == "" {
		t.Fatalf("backup_create не вернул файл: %v", out)
	}
	// Список содержит её.
	_, out = post(t, srv, tok, "backup_list", `{}`, true)
	items, _ := out["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("backup_list пуст: %v", out)
	}
	// Предпросмотр различий.
	_, out = post(t, srv, tok, "backup_preview", `{"name":"`+file+`"}`, true)
	if _, ok := out["diff"].([]any); !ok {
		t.Fatalf("backup_preview без diff: %v", out)
	}
	expectedRevision, ok := out["expected_revision"].(string)
	if !ok || expectedRevision == "" {
		t.Fatalf("backup_preview не вернул ревизию: %v", out)
	}
	// Событие о создании копии попало в журнал.
	_, out = post(t, srv, tok, "events", `{"n":20}`, true)
	evs, _ := out["items"].([]any)
	found := false
	for _, e := range evs {
		if m, ok := e.(map[string]any); ok && strings.Contains(m["text"].(string), "резервная копия") {
			found = true
		}
	}
	if !found {
		t.Fatalf("в событиях нет создания копии: %v", evs)
	}
	// Восстановление — job, доходит до конца.
	_, out = post(t, srv, tok, "backup_restore", `{"name":"`+file+`","expectedRevision":"`+expectedRevision+`"}`, true)
	if out["job"] != "backup_restore" {
		t.Fatalf("backup_restore не запустил job: %v", out)
	}
	waitJob(t, srv, tok, "backup_restore")
	// После восстановления в папке копий есть автобэкап «перед восстановлением».
	_, out = post(t, srv, tok, "backup_list", `{}`, true)
	items, _ = out["items"].([]any)
	auto := false
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			if a, _ := m["auto"].(bool); a {
				auto = true
			}
		}
	}
	if !auto {
		t.Fatal("после восстановления нет автобэкапа")
	}
	// Удаление.
	_, out = post(t, srv, tok, "backup_delete", `{"name":"`+file+`"}`, true)
	if out["error"] != nil {
		t.Fatalf("backup_delete: %v", out)
	}
}

func TestUpdSetValidation(t *testing.T) {
	srv, tok := setupPanel(t)
	_, out := post(t, srv, tok, "upd_set", `{"check_h":7,"night":false,"time":"04:40"}`, true)
	if out["error"] == nil {
		t.Fatalf("upd_set принял интервал 7: %v", out)
	}
	_, out = post(t, srv, tok, "upd_set", `{"check_h":12,"night":true,"time":"5:7"}`, true)
	if out["error"] != nil {
		t.Fatalf("upd_set отклонил корректные значения: %v", out)
	}
	if out["time"] != "05:07" || out["check_h"].(float64) != 12 {
		t.Fatalf("upd_set не нормализовал значения: %v", out)
	}
	_, out = post(t, srv, tok, "upd_get", `{}`, true)
	if out["check_h"].(float64) != 12 || out["night"] != true {
		t.Fatalf("upd_get не отражает сохранённое: %v", out)
	}
}

func TestDirectSetViaAPI(t *testing.T) {
	srv, tok := setupPanel(t)
	_, out := post(t, srv, tok, "direct_set", `{"on":true}`, true)
	if out["job"] != "direct_all" {
		t.Fatalf("direct_set не запустил job: %v", out)
	}
	waitJob(t, srv, tok, "direct_all")
	_, out = post(t, srv, tok, "status", `{}`, true)
	if out["direct"] != true {
		t.Fatalf("статус не показывает включённый режим: direct=%v", out["direct"])
	}
	// Запуск компонента в режиме «Всё напрямую» — понятная ошибка, а не тихий старт.
	_, out = post(t, srv, tok, "zapret_action", `{"action":"start"}`, true)
	if out["error"] == nil {
		t.Fatal("zapret_action start в режиме «Всё напрямую» не дал ошибки")
	}
	_, out = post(t, srv, tok, "direct_set", `{"on":false}`, true)
	waitJob(t, srv, tok, "direct_all")
	_, out = post(t, srv, tok, "status", `{}`, true)
	if out["direct"] != false {
		t.Fatalf("режим не выключился: direct=%v", out["direct"])
	}
	if resp, _ := post(t, srv, tok, "self_check", `{}`, true); resp.StatusCode != http.StatusOK {
		t.Fatal("панель не отвечает после цикла «Всё напрямую»")
	}
}
