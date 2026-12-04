package web

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/byetube"
	"github.com/zapretmanager/zmwin/internal/routing"
	"github.com/zapretmanager/zmwin/internal/tg"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Scheduled update checks and the nightly auto-update (П11; router 4.68 —
// a version-check schedule, 4.61 — the panel and all components update at
// night with a journal). The journal lives in logs\updates.log and is
// mirrored into the events journal.

type updState struct {
	LastCheck int64  `json:"last_check"`
	LastNight string `json:"last_night"` // 2006-01-02
}

var updKV = app.NewKV("updcheck")

func loadUpdState() updState {
	var st updState
	updKV.Load(&st)
	return st
}

func updJournal(format string, a ...any) {
	text := fmt.Sprintf(format, a...)
	p := app.P("logs", "updates.log")
	if f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString(time.Now().Format("2006-01-02 15:04:05 ") + text + "\n")
		_ = f.Close()
	}
	app.Event("update", text)
}

// checkDue: the version check runs when the configured interval has elapsed.
func checkDue(hours int, last, now time.Time) bool {
	if hours <= 0 {
		return false
	}
	return now.Sub(last) >= time.Duration(hours)*time.Hour
}

// nightDue: the nightly update runs once a day at the configured HH:MM.
func nightDue(timeStr, lastNight string, now time.Time) bool {
	return timeStr != "" && now.Format("15:04") == timeStr && lastNight != now.Format("2006-01-02")
}

// SchedTick is called by the core scheduler every minute.
func SchedTick(now time.Time) {
	s := app.S()
	st := loadUpdState()
	changed := false
	if checkDue(s.UpdCheckH, time.Unix(st.LastCheck, 0), now) {
		st.LastCheck = now.Unix()
		changed = true
		// In console mode the check also writes to the manager log: the
		// console's «События» block is how the user learns an update
		// exists (1.3.5).
		go versionCheckMode(app.ConsoleMode)
	}
	if s.NightUpd && nightDue(s.NightUpdTime, st.LastNight, now) {
		st.LastNight = now.Format("2006-01-02")
		changed = true
		if app.ConsoleMode {
			// 1.3.5: in console mode the night update only NOTIFIES. The
			// console is not an unattended host — a 03:00 apply would
			// replace components while nobody watches the window, and
			// closing the window mid-apply would cut it off. The check
			// line lands in the log (the console «События» block) and in
			// the update journal; applying stays a deliberate click.
			go versionCheckMode(true)
		} else if err := app.StartJob("night_update", "Ночное обновление компонентов", NightUpdate); err != nil {
			updJournal("ночное обновление не запустилось: %v", err)
		}
	}
	if changed {
		_ = updKV.Save(st)
	}
}

func versionCheck() { versionCheckMode(false) }

func versionCheckMode(consoleNotify bool) {
	defer func() { _ = recover() }()
	items, _ := Versions(true)["items"].([]VerItem)
	var newer []string
	for _, it := range items {
		if it.Newer {
			newer = append(newer, it.Name+" → "+it.Latest)
		}
	}
	if len(newer) > 0 {
		updJournal("проверка версий: есть обновления — %s", strings.Join(newer, ", "))
		if consoleNotify {
			app.Logf("доступно обновление: %s — в режиме трея обновление применяется вручную из панели", strings.Join(newer, ", "))
		}
	}
}

// NightUpdate updates every component with a newer release and the panel
// itself last (a self-update restarts the service). Every step is journaled.
func NightUpdate(j *app.Job) error {
	j.Say("==> Ночное обновление: проверяем версии компонентов")
	updJournal("ночное обновление запущено")
	if err := app.AutoBackup("перед ночным обновлением"); err != nil {
		j.Say("!! Автобэкап не удался: %v", err)
		updJournal("автобэкап перед ночным обновлением не удался: %v", err)
	}
	items, _ := Versions(true)["items"].([]VerItem)
	updated := 0
	var selfItem *VerItem
	for i := range items {
		it := items[i]
		if !it.Newer {
			continue
		}
		if it.ID == "self" {
			selfItem = &items[i]
			continue
		}
		j.Say("==> Обновляем %s: %s → %s", it.Name, it.Installed, it.Latest)
		if err := updateOne(j, it.ID); err != nil {
			j.Say("!! %s: %v", it.Name, err)
			updJournal("%s: ошибка обновления: %v", it.Name, err)
			continue
		}
		updated++
		updJournal("%s обновлён до %s", it.Name, it.Latest)
	}
	if selfItem != nil {
		j.Say("==> Обновляем Zapret Manager последним: %s → %s", selfItem.Installed, selfItem.Latest)
		updJournal("Zapret Manager обновляется до %s", selfItem.Latest)
		return SelfUpdate(j) // swaps the exe and restarts the service
	}
	if updated == 0 {
		j.Say("==> Всё актуально, обновлять нечего")
		updJournal("ночное обновление: всё актуально")
	} else {
		j.Say("==> Ночное обновление завершено, обновлено компонентов: %d", updated)
		updJournal("ночное обновление завершено, обновлено компонентов: %d", updated)
	}
	return nil
}

func updateOne(j *app.Job, id string) error {
	switch id {
	case "zapret":
		return zapret.Install(j)
	case "zapret2":
		return zapret.Install2(j)
	case "mihomo":
		return routing.Install(j)
	case "byedpi":
		return byetube.Install(j)
	case "tg-go":
		return tg.Install(j, "go")
	case "tg-rs":
		return tg.Install(j, "rs")
	}
	return fmt.Errorf("неизвестный компонент %s", id)
}

// UpdLog returns the tail of the update journal.
func UpdLog(n int) []string { return app.TailFile(app.P("logs", "updates.log"), n) }
