// Package core boots the manager inside the service: restores every enabled component, runs the
// scheduler (the router's cron jobs) and puts the system back in order on shutdown.
package core

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
	"github.com/zapretmanager/zmwin/internal/byetube"
	"github.com/zapretmanager/zmwin/internal/ctl"
	"github.com/zapretmanager/zmwin/internal/doh"
	"github.com/zapretmanager/zmwin/internal/hosts"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/routing"
	"github.com/zapretmanager/zmwin/internal/tg"
	"github.com/zapretmanager/zmwin/internal/web"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// bootDoneCh is closed when the asynchronous boot sequence finishes.
// Shutdown waits on it: teardown racing a half-finished boot would make
// restore and apply fight over the same system settings. Set by Run.
var bootDoneCh chan struct{}
var bootMu sync.Mutex
var shutdownOnce sync.Once

// bootWaitLimit bounds Shutdown's wait for the async boot. A boot wedged
// on the network must not hang teardown forever: the service stop would
// be killed mid-restore and leave replaced DNS/PAC behind. Restoring
// after the limit races a still-applying boot, but a bounded race beats
// a certain dirty exit.
var bootWaitLimit = 30 * time.Second

// waitBoot reports whether boot finished within limit. A nil channel
// (boot never started) counts as finished.
func waitBoot(done <-chan struct{}, limit time.Duration) bool {
	if done == nil {
		return true
	}
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// Run starts the panel and all components; it blocks until ctx is cancelled.
func Run(ctx context.Context) error {
	if err := app.InitializeUIMode(); err != nil {
		return err
	}
	app.EnsureDirs()
	secureState()
	_ = web.Token()
	app.Logf("Zapret Manager %s starting (base %s)", app.Version, app.Base)
	healPreviousExit()
	settleHostBooks()

	// Restore only strategy data before exposing APIs. The launch
	// gate remains closed until routing publishes its first policy.
	zapret.RecoverTest()

	errc := make(chan error, 1)
	go func() { errc <- web.Serve(ctx) }()
	go ctl.Serve() // tray control channel (1.3.6) — every host serves it

	bootDone := make(chan struct{})
	bootMu.Lock()
	bootDoneCh = bootDone
	bootMu.Unlock()
	go func() {
		defer close(bootDone)
		boot()
	}()
	go scheduler(ctx)

	select {
	case <-ctx.Done():
	case err := <-errc:
		if err != nil {
			Shutdown()
			return err
		}
	}
	Shutdown()
	return nil
}

func boot() {
	defer func() {
		if r := recover(); r != nil {
			app.Logf("boot panic: %v", r)
		}
	}()
	if !app.Dev && (app.ServiceMode || app.ConsoleMode) {
		defer func() {
			if err := osx.SyncAppIconShortcuts(); err != nil {
				app.Logf("shortcut icon: %v", err)
			}
		}()
	}
	if app.S().DirectAll {
		// «Всё напрямую» (П11) переживает перезапуск службы: компоненты
		// остаются выключенными, пока пользователь не выключит режим.
		app.Logf("«Всё напрямую»: компоненты не запускаются")
		// Still stop helpers a dirty exit may have left running:
		// DirectAll means nothing of ours routes traffic.
		routing.Stop()
		tg.StopAll()
		byetube.Shutdown()
		doh.Shutdown()
		return
	}
	// Each component is isolated: a panic in one must not leave the
	// rest unbooted (partial boot with no signal which half applied).
	safe("boot-doh", func() {
		if err := doh.Apply(); err != nil {
			app.Logf("doh: %v", err)
		}
	})
	safe("boot-tg", tg.Boot)
	safe("boot-byetube", byetube.Boot)
	safe("boot-routing", routing.Boot)
}

// settleHostBooks performs the boot accounting of a real host process.
// The host (the service, or the console window since 1.3.5) IS the
// installation — it runs from the installed copy — so it records the
// version actually serving (the 1.3.4 update gate reads it) and settles
// a pending self-update marker. A foreground/debug run is not the
// installation and must not pose as it.
func settleHostBooks() {
	if app.ServiceMode || app.ConsoleMode {
		app.NoteInstalledVersion()
		web.CheckUpdateMarker()
	}
}

// healPreviousExit detects a previous host that died without a clean
// Shutdown (task kill, power loss, a window close the handler could not
// finish) via running.lock and puts the system back BEFORE this boot
// applies anything of its own. The healing is exactly the two restore
// halves of a clean Shutdown — the DoH restore and the PAC removal —
// and nothing wider: they restore precisely what a dirty exit leaves
// behind (a replaced system DNS, an enabled PAC), each from its own
// persisted state, and both are no-ops when nothing was applied.
func healPreviousExit() {
	if rec, ok := app.ReadRunLock(); ok && rec.PID != os.Getpid() && !osx.ProcessAlive(rec.PID) {
		app.Logf("прошлый выход был аварийным (хост pid %d не завершил работу) — возвращаем настройки сети до старта", rec.PID)
		doh.Shutdown()
		byetube.Shutdown()
	}
	app.WriteRunLock()
}

// Shutdown stops helpers and restores DNS / proxy settings so the PC keeps working without us.
//
// The first step cancels every running job (1.3.5, variant (a)): job
// contexts derive from context.Background, not from the core context,
// so without an explicit cancellation a job (a lists update, an engine
// restart) would keep mutating the system while the teardown restores
// it. The teardown then waits for the asynchronous boot to finish —
// restoring settings a half-finished boot is still applying is a race
// with no winner — and only then restores. The running.lock is removed
// last: its presence with a dead owner is how the next boot detects
// this exit was dirty.
func Shutdown() {
	shutdownOnce.Do(shutdown)
}

func shutdown() {
	if n := app.CancelAllJobs(); n > 0 {
		app.Logf("shutdown: отменено фоновых задач: %d", n)
	}
	bootMu.Lock()
	done := bootDoneCh
	bootMu.Unlock()
	if !app.WaitJobs(10 * time.Second) {
		app.Logf("shutdown: jobs did not finish in 10s, restoring anyway")
	}
	if !waitBoot(done, bootWaitLimit) {
		app.Logf("shutdown: boot did not finish in %s, restoring anyway", bootWaitLimit)
	}

	app.Logf("shutdown")
	// TUN first: restoring DNS/PAC while Mihomo still intercepts
	// leaves a window where plain DNS is hijacked by a dying TUN.
	routing.Stop()
	byetube.Shutdown()
	doh.Shutdown()
	tg.StopAll()
	// AmneziaWG tunnels are separate services: nothing stops them by
	// itself when the host goes down. Since 1.3.7 the stop lives here,
	// for every host — in 1.3.5/1.3.6 only the console exit path did
	// it, and a service-mode «Выключить всё» left tunnels routing.
	if names := awg.StopAllRunning(); len(names) > 0 {
		app.Logf("shutdown: остановлены туннели AmneziaWG: %v", names)
	}
	osx.StopAll()
	app.ClearRunLock()
}

// scheduler replaces the router's crontab entries.
func scheduler(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	lastMinute := ""
	lastDNS := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			minute := now.Format("15:04")
			if minute == lastMinute {
				continue
			}
			lastMinute = minute
			safe("tg", tg.Tick)
			safe("routing", func() { routing.Tick(ctx, now) })
			// version check schedule + nightly auto-update (П11)
			safe("upd", func() { web.SchedTick(now) })
			// daily hosts list refresh (hosts_auto_tick): ~04:MM, minute fixed at enable time
			if hosts.Due(now) {
				go safe("hosts", func() { hosts.AutoTick(ctx) })
			}
			// WARP autofix (awgfix): the tick itself applies the 5/15/30 min interval
			go safe("awgfix", func() { awg.FixTick(ctx) })
			if time.Since(lastDNS) > time.Minute {
				lastDNS = time.Now()
				safe("doh", doh.Watch)
			}
			s := app.S()
			// exclusion list refresh: hN = every N hours at :17
			if s.ExclAuto != "" && s.ExclAuto != "off" && now.Minute() == 17 {
				var h int
				fmt.Sscanf(s.ExclAuto, "h%d", &h)
				if h > 0 && now.Hour()%h == 0 {
					go safe("excl", func() { zapret.ExclTick(ctx) })
				}
			}
			// scheduled auto-best: several times and/or every N hours, weekdays
			abTimes, _ := zapret.ParseAutobestTimes(s.AutobestTimes)
			if len(abTimes) == 0 && s.AutobestTime != "" {
				abTimes = []string{s.AutobestTime}
			}
			abDays, _ := zapret.ParseAutobestDays(s.AutobestDays)
			var abLast time.Time
			if last := zapret.AutoLastGet(); last != nil {
				abLast = time.Unix(last.At, 0)
			}
			if zapret.AutobestDue(now, abTimes, s.AutobestIntervalH, abDays, abLast) && zapret.Installed() && s.ZapretEnabled && !s.DirectAll {
				if _, busy := app.BusyJob(); !busy {
					_ = app.StartJob("strategy_test", "Автоподбор стратегии", zapret.AutoBest)
				}
			}
			// daily ByeDPI auto-selection (П12): ~04:MM, the minute and the
			// once-a-day guard live in byetube.Due
			if byetube.Due(now) && byetube.Installed() && !s.DirectAll {
				if _, busy := app.BusyJob(); !busy {
					_ = app.StartJob("byetube_auto", "Автоподбор ByeDPI", byetube.AutoPick)
				}
			}
		}
	}
}

func safe(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			app.Logf("scheduler %s panic: %v", name, r)
			return
		}
	}()
	fn()
}

// secureState limits state\ (token, keys, configs) to Administrators and SYSTEM.
func secureState() {
	if app.Dev {
		return
	}
	marker := app.P("state", ".acl")
	if app.Exists(marker) {
		return
	}
	_, err := osx.Run(nil, 30*time.Second, "icacls", app.StateDir, "/inheritance:r", "/grant:r", "*S-1-5-32-544:(OI)(CI)F", "*S-1-5-18:(OI)(CI)F")
	if err == nil {
		_ = os.MkdirAll(app.P("awg"), 0o700)
		_, _ = osx.Run(nil, 30*time.Second, "icacls", app.P("awg"), "/inheritance:r", "/grant:r", "*S-1-5-32-544:(OI)(CI)F", "*S-1-5-18:(OI)(CI)F")
		app.Touch(marker)
	}
}
