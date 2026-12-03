package zapret

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------- пост-1.3.0: crashErr в пути Restart — флаг для карточной кнопки ----------

// Остаток дефекта 1.2.1/1.2.2: текст ExeGone (crashError) обещает кнопку
// «Разрешить в Защитнике и повторить» в карточке установки, а карточка рисует
// её только по флагу defender_blocked. В путях Restart()/Restart2() флаг не
// ставил никто (это не джобы — механизма SetAction там нет): после мгновенного
// выхода при исчезнувшем exe пользователь читал обещание, открывал карточку —
// кнопки не было. crashErr — единственная точка рождения этого текста, теперь
// при ExeGone он ставит флаг той же стороны.
func TestCrashErrGoneExeSetsDefenderFlag(t *testing.T) {
	setDefenderFlag("zapret", false)
	t.Cleanup(func() { setDefenderFlag("zapret", false) })
	gone := filepath.Join(t.TempDir(), "winws.exe")
	err := crashErr("winws", "zapret", ProcName, gone)
	if err == nil || !strings.Contains(err.Error(), "«Разрешить в Защитнике и повторить»") {
		t.Fatalf("текст не называет карточную кнопку: %v", err)
	}
	if !DefenderBlocked() {
		t.Fatal("флаг defender_blocked не выставлен — карточка кнопку не нарисует")
	}
}

// Та же пара текст+флаг для Zapret2 — флаг обязан быть второй стороны.
func TestCrashErrGoneExeSetsDefenderFlag2(t *testing.T) {
	setDefenderFlag("zapret2", false)
	t.Cleanup(func() { setDefenderFlag("zapret2", false) })
	gone := filepath.Join(t.TempDir(), "winws2.exe")
	err := crashErr("winws2", "zapret2", Proc2Name, gone)
	if err == nil || !strings.Contains(err.Error(), "«Разрешить в Защитнике и повторить»") {
		t.Fatalf("текст не называет карточную кнопку: %v", err)
	}
	if !DefenderBlocked2() {
		t.Fatal("флаг defender_blocked для Zapret2 не выставлен")
	}
}

// Exe на месте — падение по другой причине: ни обещания кнопки в тексте,
// ни флага (кнопка лечит не этот случай).
func TestCrashErrPresentExeNoFlag(t *testing.T) {
	setDefenderFlag("zapret", false)
	t.Cleanup(func() { setDefenderFlag("zapret", false) })
	exe := filepath.Join(t.TempDir(), "winws.exe")
	if err := os.WriteFile(exe, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := crashErr("winws", "zapret", ProcName, exe)
	if err == nil {
		t.Fatal("нет ошибки мгновенного выхода")
	}
	if strings.Contains(err.Error(), "Разрешить в Защитнике") {
		t.Fatalf("exe на месте, а текст обещает кнопку Защитника: %v", err)
	}
	if DefenderBlocked() {
		t.Fatal("флаг выставлен без исчезновения exe")
	}
}
