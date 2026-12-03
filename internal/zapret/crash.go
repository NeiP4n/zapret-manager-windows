package zapret

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// crashFacts — факты о демоне, завершившемся сразу после запуска, собранные в
// момент проверки: код выхода, текст завершения от супервизора, хвост лога
// (это и есть захваченные stdout+stderr пробного запуска — супервизор пишет их
// в logs\<name>.log) и на месте ли exe-файл.
type crashFacts struct {
	ExitCode *int
	LastErr  string
	Tail     []string
	ExeName  string
	ExeGone  bool
}

// crashTailLimit — разумный предел хвоста вывода в тексте ошибки.
const crashTailLimit = 600

// crashError собирает человеческую ошибку мгновенного выхода winws/winws2.
// Раньше сюда подставлялся только хвост лога, и при пустом логе пользователь
// видел «завершился сразу после запуска: » — пустое двоеточие без единого
// факта, диагностировать по которому нечего.
func crashError(label string, f crashFacts) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s завершился сразу после запуска.", label)
	if f.ExeGone {
		fmt.Fprintf(&b, "\nФайл %s исчез после распаковки — почти наверняка его удалил Защитник Windows (известное ложное срабатывание на winws). Добавьте папку программы в исключения Защитника — кнопка «Разрешить в Защитнике и повторить» в карточке установки — и повторите установку.", f.ExeName)
	}
	switch {
	case f.ExitCode != nil:
		fmt.Fprintf(&b, "\nКод выхода: %d.", *f.ExitCode)
	case f.LastErr != "":
		fmt.Fprintf(&b, "\nЗавершение: %s.", strings.TrimSuffix(f.LastErr, "."))
	}
	if tail := crashTail(f.Tail); tail != "" {
		b.WriteString("\nВывод процесса:\n" + tail)
	} else if !f.ExeGone {
		b.WriteString("\nВывод процесса пуст — процесс не успел ничего сообщить.")
	}
	return b.String()
}

// crashTail чистит хвост лога: пустые строки долой, общий объём — не больше лимита.
func crashTail(lines []string) string {
	var keep []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			keep = append(keep, l)
		}
	}
	s := strings.Join(keep, "\n")
	if len(s) > crashTailLimit {
		s = "…" + s[len(s)-crashTailLimit:]
	}
	return s
}

// crashErr собирает факты по мгновенно упавшему демону и возвращает готовую ошибку.
func crashErr(label, name, exe string) error {
	st := osx.ProcStatus(name)
	return errors.New(crashError(label, crashFacts{
		ExitCode: st.ExitCode,
		LastErr:  st.LastErr,
		Tail:     osx.TailLog(name, 8),
		ExeName:  filepath.Base(exe),
		ExeGone:  !app.Exists(exe),
	}))
}
