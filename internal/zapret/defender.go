package zapret

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"syscall"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// Windows Defender routinely flags the unsigned winws binaries as a virus /
// potentially unwanted software (error 225, ERROR_VIRUS_INFECTED) and deletes
// or blocks the downloaded archive during install. The panel's answer is NOT
// to disable the antivirus: the user presses «Разрешить в Защитнике и
// повторить», and only then does the service add the app's own data folder to
// the Defender exclusions and retry the install.

// defenderBlockedErr reports whether an install/download/unzip error looks
// like Defender blocking the app's files: error 225, the «virus or
// potentially unwanted software» wording (EN/RU), or an access denial to a
// file inside the app's own folder.
func defenderBlockedErr(err error) bool {
	if err == nil {
		return false
	}
	var en syscall.Errno
	if errors.As(err, &en) && en == 225 {
		return true
	}
	low := strings.ToLower(err.Error())
	for _, p := range []string{"virus", "вирус", "potentially unwanted", "нежелательн", "error 225", "ошибка 225", "error_virus_infected"} {
		if strings.Contains(low, p) {
			return true
		}
	}
	denied := strings.Contains(low, "access is denied") || strings.Contains(low, "отказано в доступе")
	if denied && strings.Contains(normPathText(err.Error()), normPathText(app.Base)) {
		return true
	}
	return false
}

// normPathText unifies case and separators for path containment checks:
// Windows paths in error texts and in app.Base may differ in both.
func normPathText(s string) string { return strings.ReplaceAll(strings.ToLower(s), "\\", "/") }

// ---- «blocked» flags the panel renders the allow-button from ----

type defenderState struct {
	Zapret  bool `json:"zapret"`
	Zapret2 bool `json:"zapret2"`
}

var defenderKV = app.NewKV("defender")

func defenderFlags() defenderState {
	var s defenderState
	defenderKV.Load(&s)
	return s
}

func setDefenderFlag(which string, on bool) {
	s := defenderFlags()
	switch which {
	case "zapret":
		s.Zapret = on
	case "zapret2":
		s.Zapret2 = on
	}
	_ = defenderKV.Save(s)
}

// DefenderBlocked reports a recorded Defender block of the Zapret install.
func DefenderBlocked() bool { return defenderFlags().Zapret }

// DefenderBlocked2 reports a recorded Defender block of the Zapret2 install.
func DefenderBlocked2() bool { return defenderFlags().Zapret2 }

// defenderInstallErr records the block and returns the user-facing error for a
// Defender-blocked install: what happened, that the antivirus stays on, and
// the confirmation button it names. The text deliberately names the button
// without locating it in another view: in the panel the error is read in the
// job dialog, and since 1.2.2 that same dialog carries the button (see
// defenderJobErr); the install card renders it too (defBlock).
func defenderInstallErr(which string, err error) error {
	setDefenderFlag(which, true)
	return fmt.Errorf("Защитник Windows заблокировал файлы при установке (ошибка 225 — winws принят за вирус или нежелательное ПО; это известное ложное срабатывание).\n"+
		"Антивирус отключать не нужно: нажмите кнопку «Разрешить в Защитнике и повторить» — она добавит папку программы в исключения Защитника и повторит установку.\n"+
		"Исходная ошибка: %v", err)
}

// defenderJobErr is defenderInstallErr for a job context: it also marks the
// job with the follow-up action, so the job dialog shows the very button the
// error text names — in the same window. In 1.2.1 the text pointed at the
// install card, but the card sits behind the open job dialog and re-renders
// only after the dialog closes, so at the moment of the error the promised
// button was nowhere on screen.
func defenderJobErr(j *app.Job, which string, err error) error {
	j.SetAction("defender:" + which)
	return defenderInstallErr(which, err)
}

// Exclusion executors — package vars so tests substitute their own.
var (
	defenderAdd  = osx.AddDefenderExclusion
	defenderList = osx.DefenderExclusions
)

// defenderEnsure adds the app's data folder to the Defender exclusions and
// verifies the exclusion really appeared. The folder covers both the
// downloaded archives (tmp) and the installed winws (bin) — both live under
// app.Base. Nothing outside the app's own folders is ever excluded.
func defenderEnsure(ctx context.Context) error {
	dir := app.Base
	if err := defenderAdd(ctx, dir); err != nil {
		return defenderManualErr("не удалось добавить исключение Защитника: "+err.Error(), dir)
	}
	list, err := defenderList(ctx)
	if err != nil {
		return defenderManualErr("не удалось проверить исключения Защитника: "+err.Error(), dir)
	}
	if !osx.DefenderExcludes(list, dir) {
		return defenderManualErr("исключение не появилось в настройках Защитника — возможно, мешает защита от подделки (Tamper Protection) или групповая политика", dir)
	}
	return nil
}

// defenderManualErr is the honest failure of the one-click path: the reason
// plus the manual instruction (the same steps as the README section).
func defenderManualErr(why, dir string) error {
	return fmt.Errorf("%s\n\nДобавьте исключение вручную: Безопасность Windows → Защита от вирусов и угроз → Параметры защиты от вирусов и других угроз → Исключения → Добавить исключение → Папка → %s\nПодробнее — в README, раздел «Если Windows Defender блокирует установку»", why, dir)
}

// DefenderAllowAndInstall is the job behind the panel button for Zapret: the
// button press IS the user's confirmation.
func DefenderAllowAndInstall(j *app.Job) error { return defenderAllow(j, "zapret", Install) }

// DefenderAllowAndInstall2 is the same job for Zapret2.
func DefenderAllowAndInstall2(j *app.Job) error { return defenderAllow(j, "zapret2", Install2) }

func defenderAllow(j *app.Job, which string, install func(*app.Job) error) error {
	j.Say("==> Добавляем папку программы в исключения Защитника Windows: %s", app.Base)
	j.Say("   Сам антивирус не отключается — исключение только для папки Zapret Manager.")
	if err := defenderEnsure(j.Ctx()); err != nil {
		return err
	}
	j.Say("   ✓ Исключение на месте")
	setDefenderFlag(which, false)
	j.Say("==> Повторяем установку")
	return install(j)
}
