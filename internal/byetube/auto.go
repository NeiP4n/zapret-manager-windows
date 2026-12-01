package byetube

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Daily auto-selection of the ByeDPI strategy (П12; the router added it in
// 4.86): once a day, at ~04:MM with the minute fixed when the mode is enabled
// (the same formula as the hosts daily refresh), the usual strategy test runs
// as a job and its winner replaces the current options — but only when it is
// noticeably better, mirroring the Zapret autobest margin. Every run lands in
// a journal of the last 5, shown on the ByeTube page.

type AutoEntry struct {
	At     int64  `json:"at"`
	Best   string `json:"best"`
	BestOK int    `json:"best_ok"`
	Total  int    `json:"total"`
	CurOK  int    `json:"cur_ok"` // −1: the current options were not among the candidates
	Cur    string `json:"cur"`
	Result string `json:"result"` // applied | kept | none | error
}

type AutoInfo struct {
	On   bool        `json:"on"`
	At   string      `json:"at"` // "04:MM" while on
	Last int64       `json:"last"`
	Err  string      `json:"err,omitempty"`
	Log  []AutoEntry `json:"log"`
}

var autoLogKV = app.NewKV("byetube_autolog")

// autoLogMax is the journal depth (the Zapret autobest journal keeps 5 too).
const autoLogMax = 5

func AutoLog() []AutoEntry {
	var log []AutoEntry
	autoLogKV.Load(&log)
	if log == nil {
		return []AutoEntry{}
	}
	return log
}

func pushAutoLog(e AutoEntry) {
	log := append([]AutoEntry{e}, AutoLog()...)
	if len(log) > autoLogMax {
		log = log[:autoLogMax]
	}
	_ = autoLogKV.Save(&log)
}

func autoInfo(c Config) AutoInfo {
	ai := AutoInfo{On: c.AutoOn, Last: c.AutoLast, Err: c.AutoErr, Log: AutoLog()}
	if c.AutoOn {
		ai.At = fmt.Sprintf("04:%02d", c.AutoMin)
	}
	return ai
}

// SetAuto switches the daily auto-selection. Enabling fixes the minute of
// the run (Unix()/7%50+5, the hosts formula), so the load spreads over the
// hour instead of every installation firing at 04:00 sharp.
func SetAuto(on bool) error {
	mu.Lock()
	defer mu.Unlock()
	c := load()
	c.AutoOn = on
	if on && c.AutoMin == 0 {
		c.AutoMin = int(time.Now().Unix()/7%50) + 5
	}
	if err := kv.Save(&c); err != nil {
		return err
	}
	if on {
		app.Logf("ByeTube: ежедневный автоподбор включён, запуск около 04:%02d", c.AutoMin)
	} else {
		app.Logf("ByeTube: ежедневный автоподбор выключен")
	}
	return nil
}

// Due reports whether the daily run should start at this minute: ByeTube on,
// the mode on, ~04:MM with the fixed minute, and not already run today.
func Due(now time.Time) bool {
	c := load()
	if !c.AutoOn || !c.Enabled {
		return false
	}
	if now.Hour() != 4 || now.Minute() != c.AutoMin {
		return false
	}
	if c.AutoLast > 0 {
		lt := time.Unix(c.AutoLast, 0)
		if lt.Year() == now.Year() && lt.YearDay() == now.YearDay() {
			return false
		}
	}
	return true
}

// autoNeed is the "noticeably better" margin, the same rule as the Zapret
// autobest: 5% of the targets, at least 2. Below it a leader is noise.
func autoNeed(total int) int {
	n := total * 5 / 100
	if n < 2 {
		n = 2
	}
	return n
}

// decideAuto is the pure verdict of a finished test run: apply the leader or
// keep the current options. best/cur are the winning and current rows' scores
// (curOK −1 = the current options were not tested, e.g. hand-written ones).
func decideAuto(bestOpts, curOpts string, bestOK, curOK, total int) (apply bool, why string) {
	if bestOK <= 0 {
		return false, "ни одна стратегия не открыла ни одного адреса"
	}
	if bestOpts == curOpts {
		return false, "текущая стратегия и есть лучшая"
	}
	if curOK >= 0 && bestOK-curOK < autoNeed(total) {
		return false, "лучшая не заметно лучше текущей"
	}
	return true, ""
}

var autoBusy atomic.Bool

// AutoPick is the daily run itself (a job): the standard test, then the
// winner is applied only when decideAuto says so. The outcome is journaled
// either way.
func AutoPick(j *app.Job) error {
	if !autoBusy.CompareAndSwap(false, true) {
		return fmt.Errorf("автоподбор ByeDPI уже идёт")
	}
	defer autoBusy.Store(false)
	mu.Lock()
	cur := load().Opts
	mu.Unlock()
	e := AutoEntry{At: time.Now().Unix(), Cur: cur, CurOK: -1}
	finish := func(result string, err error) error {
		e.Result = result
		mu.Lock()
		c := load()
		c.AutoLast = e.At
		c.AutoErr = ""
		if err != nil {
			c.AutoErr = err.Error()
		}
		_ = kv.Save(&c)
		mu.Unlock()
		pushAutoLog(e)
		return err
	}
	j.Say("==> Ежедневный автоподбор стратегии ByeDPI")
	if !Installed() {
		j.Say("   !! ByeDPI не установлен — автоподбор пропущен")
		return finish("error", fmt.Errorf("ByeDPI не установлен"))
	}
	if err := RunTest(j, nil); err != nil {
		return finish("error", err)
	}
	if j.Stopped() {
		j.Say("==> Автоподбор остановлен — оставляем текущую стратегию")
		return finish("none", nil)
	}
	rows := Results()
	if len(rows) == 0 {
		j.Say("==> Ни одна стратегия не проверена — оставляем текущую")
		return finish("none", nil)
	}
	best := rows[0]
	e.Best, e.BestOK, e.Total = best.Opts, best.OK, best.Total
	for _, r := range rows {
		if r.Opts == cur {
			e.CurOK = r.OK
			break
		}
	}
	apply, why := decideAuto(best.Opts, cur, best.OK, e.CurOK, best.Total)
	if !apply {
		if e.CurOK >= 0 {
			j.Say("==> Оставляем текущую стратегию: %s (лучшая %d/%d, текущая %d/%d)", why, best.OK, best.Total, e.CurOK, best.Total)
		} else {
			j.Say("==> Оставляем текущую стратегию: %s (лучшая %d/%d, текущая в тест не входила)", why, best.OK, best.Total)
		}
		return finish("kept", nil)
	}
	if err := applyOpts(best.Opts); err != nil {
		return finish("error", err)
	}
	j.Say("==> Применена стратегия %s — открылось %d из %d", best.Opts, best.OK, best.Total)
	return finish("applied", nil)
}

// applyOpts stores new ciadpi options and restarts the main instance with
// them (the test instances of RunTest never touch it).
func applyOpts(opts string) error {
	mu.Lock()
	defer mu.Unlock()
	c := load()
	c.Opts = strings.Join(strings.Fields(opts), " ")
	if err := kv.Save(&c); err != nil {
		return err
	}
	return start(c)
}
