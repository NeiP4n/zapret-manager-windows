package zapret

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------- 1.2.2: кнопка Защитника — в диалоге джоба, а не только в карточке ----------

// defenderJobErr одним местом: помечает джоб действием defender:<which>
// (панель по нему рисует кнопку в том же диалоге), ставит флаг карточки и
// возвращает текст, который называет именно эту кнопку и не ссылается на
// карточку за открытым диалогом (баг 1.2.1).
func TestDefenderJobErrMarksJob(t *testing.T) {
	setDefenderFlag("zapret", false)
	t.Cleanup(func() { setDefenderFlag("zapret", false) })
	var got error
	name := "test_defender_job"
	if err := app.StartJob(name, "Тест Защитника", func(j *app.Job) error {
		got = defenderJobErr(j, "zapret", errors.New(`open C:\ProgramData\ZapretManager\tmp\zapret.zip: Operation did not complete successfully because the file contains a virus or potentially unwanted software`))
		return got
	}); err != nil {
		t.Fatal(err)
	}
	var st app.JobStatus
	for i := 0; i < 100; i++ {
		st = app.JobState(name)
		if st.Exists && !st.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !st.Failed || st.Action != "defender:zapret" {
		t.Fatalf("состояние джоба: %+v", st)
	}
	if !DefenderBlocked() {
		t.Fatal("флаг defender_blocked не выставлен")
	}
	if got == nil || !strings.Contains(got.Error(), "«Разрешить в Защитнике и повторить»") {
		t.Fatalf("текст ошибки не называет кнопку: %v", got)
	}
	if strings.Contains(got.Error(), "в карточке установки") {
		t.Fatalf("текст всё ещё ссылается на карточку за диалогом: %v", got)
	}
}

// Та же пометка для Zapret2 — действие обязано вести на z2-кнопку.
func TestDefenderJobErrMarksJob2(t *testing.T) {
	setDefenderFlag("zapret2", false)
	t.Cleanup(func() { setDefenderFlag("zapret2", false) })
	name := "test_defender_job2"
	if err := app.StartJob(name, "Тест Защитника 2", func(j *app.Job) error {
		return defenderJobErr(j, "zapret2", errors.New("ошибка 225"))
	}); err != nil {
		t.Fatal(err)
	}
	var st app.JobStatus
	for i := 0; i < 100; i++ {
		st = app.JobState(name)
		if st.Exists && !st.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !st.Failed || st.Action != "defender:zapret2" {
		t.Fatalf("состояние джоба: %+v", st)
	}
	if !DefenderBlocked2() {
		t.Fatal("флаг defender_blocked для Zapret2 не выставлен")
	}
}
