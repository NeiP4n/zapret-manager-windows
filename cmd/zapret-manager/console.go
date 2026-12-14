package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/core"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/web"
)

// ---- host mode resolution (1.3.5) ----
//
// The host mode decides who runs the manager: the tray host
// ("console" — the name is kept from 1.3.5, when this host was a
// visible console window; since 1.3.8 it has no window and lives in
// the tray) or the Windows service ("service"). An explicit settings
// value wins. With no explicit value the mode is DERIVED from the
// service state, so existing installations keep behaving exactly as
// before (a registered auto-start service means service mode) and only
// new installations land in tray mode — nobody is migrated silently.

// svcFacts is the snapshot of the service state the resolution and the
// launch fork are pure functions of.
type svcFacts struct {
	Installed bool
	Running   bool
	StartType osx.SvcStartType
}

func gatherSvcFacts() svcFacts {
	f := svcFacts{Installed: osx.ServiceInstalled(), Running: osx.ServiceRunning(), StartType: osx.StartTypeUnknown}
	if f.Installed {
		if st, err := osx.ServiceStartType(app.ServiceName); err == nil {
			f.StartType = st
		}
	}
	return f
}

// resolveHostMode maps (explicit setting, service facts) to the mode.
func resolveHostMode(explicit string, f svcFacts) string {
	if explicit == "console" || explicit == "service" {
		return explicit
	}
	if f.Installed && f.StartType == osx.StartTypeAutomatic {
		return "service"
	}
	return "console"
}

func hostMode() string { return resolveHostMode(app.S().HostMode, gatherSvcFacts()) }

// ---- the launch fork (§3.2 / §11.8) ----

type forkKind int

const (
	// forkConsole: no auto-start service competes — just be the console.
	forkConsole forkKind = iota
	// forkAskRunning: the service is running right now; Enter opens the
	// panel (the zero-risk default), 'c' offers the transition.
	forkAskRunning
	// forkAskAutoStopped: an auto-start service exists but is stopped;
	// Enter takes the console (and disables the service's auto-start),
	// 's' starts the service instead.
	forkAskAutoStopped
)

func consoleFork(f svcFacts) forkKind {
	if f.Running {
		return forkAskRunning
	}
	if f.Installed && f.StartType == osx.StartTypeAutomatic {
		return forkAskAutoStopped
	}
	return forkConsole
}

// forkAutoAction names what the fork's Enter default DOES (1.3.8):
// the action a launch with no terminal attached takes on its own.
// Pure — unit-tested.
func forkAutoAction(k forkKind) string {
	switch k {
	case forkAskRunning:
		return "panel" // Enter opens the panel, the service keeps hosting
	default:
		return "console" // Enter becomes the tray host
	}
}

// launchConsole is the no-arg / open entry in tray mode: it resolves
// the fork against a competing service and then hands over to the
// host. The fork questions are only asked when a terminal is attached
// (the launch came from cmd/PowerShell); a windowless launch (1.3.8)
// takes the Enter defaults on its own and writes that to the log —
// there is no window to ask in, and blocking on a dead stdin would
// hang the launch forever.
func launchConsole() error {
	f := gatherSvcFacts()
	switch kind := consoleFork(f); kind {
	case forkAskRunning:
		act := forkAutoAction(kind)
		if terminalAttached {
			fmt.Println("Служба Zapret Manager сейчас работает.")
			fmt.Print("Enter — открыть панель; c — перейти в режим трея (служба будет остановлена); q — выход: ")
			switch readChoice() {
			case "c":
				act = "console"
			case "q":
				act = "quit"
			}
		} else {
			app.Logf("launch: служба работает, терминала нет — развилка решена по умолчанию: открыть панель")
		}
		switch act {
		case "console":
			if err := osx.ServiceDisable(app.ServiceName); err != nil {
				return fmt.Errorf("не удалось остановить службу: %v", err)
			}
			app.Update(func(s *app.Settings) { s.HostMode = "console" })
			createShortcuts(app.ExePath(), false)
			return consoleHost()
		case "quit":
			return nil
		default:
			return openPanel()
		}
	case forkAskAutoStopped:
		act := forkAutoAction(kind)
		if terminalAttached {
			fmt.Println("Служба Zapret Manager установлена (автозапуск), но сейчас остановлена.")
			fmt.Print("Enter — работать в трее (автозапуск службы будет выключен); s — запустить службу; q — выход: ")
			switch readChoice() {
			case "s":
				act = "service"
			case "q":
				act = "quit"
			}
		} else {
			app.Logf("launch: служба остановлена, терминала нет — развилка решена по умолчанию: режим трея")
		}
		switch act {
		case "service":
			if err := osx.ServiceStart(); err != nil {
				return err
			}
			return openPanel()
		case "quit":
			return nil
		default:
			if err := osx.ServiceDisable(app.ServiceName); err != nil {
				return fmt.Errorf("не удалось выключить автозапуск службы: %v", err)
			}
			app.Update(func(s *app.Settings) { s.HostMode = "console" })
			createShortcuts(app.ExePath(), false)
			return consoleHost()
		}
	}
	return consoleHost()
}

// readChoice reads one fork answer; anything unrecognized is the
// Enter default.
func readChoice() string {
	var s string
	_, _ = fmt.Scanln(&s)
	return strings.ToLower(strings.TrimSpace(s))
}

// panelUp reports whether OUR panel already answers on the configured
// port. The token is read from the token FILE (never created here — a
// stub process must not mint one); without a readable token the
// unauthenticated PAC endpoint the panel serves is the fallback probe.
func panelUp() bool {
	if tok := strings.TrimSpace(app.ReadText(app.P("state", "token"))); len(tok) >= 32 {
		if panelStatusOK(tok) {
			return true
		}
	}
	// The fallback is also used on the tray's message thread.
	// An unresponsive panel must not block shell recovery forever.
	resp, err := (&http.Client{Timeout: 800 * time.Millisecond}).Get(web.BaseURL() + "/byetube.pac")
	if err == nil {
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}
	return false
}

func panelStatusOK(tok string) bool {
	req, err := http.NewRequest(http.MethodPost, web.BaseURL()+"/api/status", strings.NewReader("{}"))
	if err != nil {
		return false
	}
	req.Header.Set("X-ZM", "1")
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "zm_token", Value: tok})
	resp, err := (&http.Client{Timeout: 800 * time.Millisecond}).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return strings.Contains(string(b), "\"zapret\"")
}

// ---- the console host ----

// consoleHost is the console mode's single entry. Guards first (a panel
// that already answers, a console mutex held in this session), then the
// copy step: a console started from a foreign path installs itself
// (the console branch of install) and respawns from the installed copy,
// so the update gate's "the host runs from the copy" always holds.
func consoleHost() error {
	if panelUp() {
		fmt.Println("Панель уже работает — открываем её:", web.BaseURL())
		osx.OpenURL(web.LoginURL())
		return nil
	}
	acquired := false
	for deadline := time.Now().Add(2 * time.Second); ; {
		ok, _ := osx.TryConsoleMutex()
		if ok {
			acquired = true
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !acquired {
		// Another console in this session is starting right now (the
		// respawn handoff): wait for its panel instead of fighting it.
		if err := waitPanel(15 * time.Second); err == nil {
			osx.OpenURL(web.LoginURL())
			return nil
		}
		return fmt.Errorf("программа уже запускается, но панель не ответила — смотрите %s", app.P("logs", "manager.log"))
	}
	defer osx.ReleaseConsoleMutex()

	self, _ := os.Executable()
	if !sameFile(self, app.ExePath()) {
		if err := install(); err != nil {
			return err
		}
		return osx.SpawnDetached(app.ExePath(), []string{"console"})
	}
	return runConsoleSession()
}

// runConsoleSession is the tray-mode host proper: core.Run in-process,
// the tray icon hosted in-process, the panel auto-opened — and NO
// window (1.3.8; in 1.3.5–1.3.7 this same host was a visible console
// window with the text menu in front). Every designed exit path — the
// tray's or the panel's «Выключить всё», the transition to the service,
// a self-update — converges on app.RequestExit, which the watcher
// below turns into the orderly Shutdown; logoff/shutdown reach the
// host through its tray window (WM_QUERYENDSESSION) and take the same
// path. The AmneziaWG tunnels are stopped by core.Shutdown itself
// (since 1.3.7, for every host).
func runConsoleSession() error {
	app.ConsoleMode = true
	app.ToServiceHook = toServiceFromConsole
	startHostTray() // the host carries its own tray icon (1.3.6, part D)

	app.Logf("Zapret Manager %s — режим трея: хост без окна, панель %s", app.Version, web.BaseURL())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runDone := make(chan struct{})
	var runErr error
	go func() {
		runErr = core.Run(ctx)
		close(runDone)
	}()
	// The exit watcher replaces the menu loop (1.3.8): every designed
	// exit of this host — «Выключить всё» in the tray or the panel, the
	// console → service transition, a self-update's second half — goes
	// through app.RequestExit, and the watcher turns it into the same
	// orderly Shutdown the menu used to end with (cancel → core.Run
	// unwinds: engines stop, state heals, running.lock clears). A hard
	// kill leaves the lock behind and the next boot heals, as before.
	go func() {
		for {
			select {
			case <-runDone:
				return
			case <-time.After(200 * time.Millisecond):
				if app.ExitRequested() {
					cancel()
					return
				}
			}
		}
	}()
	if err := waitPanel(15 * time.Second); err == nil {
		osx.OpenURL(web.LoginURL())
	}
	<-runDone
	return runErr
}

// ---- console → service transition ----

// toServiceFromConsole is the panel's «Работа без значка (служба)»
// action (until 1.3.7 it was the console menu's item; the window and
// its menu are gone, the panel's «Режим работы» card is the front-end
// now): flip the setting FIRST (the helper's install() must resolve
// service mode), arm the detached helper with our pid, then request
// the exit — the helper starts the service only after this process is
// fully dead, so the panel port never has two owners.
func toServiceFromConsole() error {
	app.Update(func(s *app.Settings) { s.HostMode = "service" })
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, "to-service-helper", strconv.Itoa(os.Getpid()))
	cmd.Dir = app.Base
	osx.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не удалось запустить помощника перехода: %v", err)
	}
	app.RequestExit()
	return nil
}

// toServiceHelper is the detached second half of the console → service
// transition: wait for the console process to die, then run the normal
// install (the setting already says "service": register/repair the
// service, restore its automatic start, start it, fix the shortcuts).
func toServiceHelper(pidArg string) int {
	pid, _ := strconv.Atoi(pidArg)
	if pid > 0 {
		deadline := time.Now().Add(60 * time.Second)
		for osx.ProcessAlive(pid) && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
		}
		if osx.ProcessAlive(pid) {
			app.Logf("to-service-helper: консоль (pid %d) не завершилась за 60 секунд", pid)
			return 1
		}
	}
	if err := install(); err != nil {
		app.Logf("to-service-helper: %v", err)
		return 1
	}
	app.Logf("to-service-helper: служба установлена и запущена, режим — служба")
	return 0
}

// ---- console restart after a self-update ----

// consoleRestartHelper is the detached second half of a self-update in
// a foreground host (1.3.5). It waits for the old host process to exit —
// 10 seconds of grace for the orderly path (the host was asked to exit
// via app.RequestExit), then TerminateProcess by design: a host that
// ignores the request must not veto its own update — the next boot
// heals the system state a hard kill leaves behind (running.lock).
// Once the old process is dead it raises a fresh windowless host from
// the installed (already swapped-in) copy and records the outcome in
// the update marker.
func consoleRestartHelper(pidArg string) int {
	fail := func(format string, a ...any) int {
		msg := fmt.Sprintf(format, a...)
		app.Logf("console-restart-helper: %s", msg)
		web.NoteUpdateHelper(msg)
		return 1
	}
	pid, _ := strconv.Atoi(pidArg)
	if pid <= 0 {
		return fail("не задан pid старого хоста")
	}
	deadline := time.Now().Add(10 * time.Second)
	for osx.ProcessAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	if osx.ProcessAlive(pid) {
		app.Logf("console-restart-helper: хост (pid %d) не вышел за 10 секунд — завершаем принудительно", pid)
		osx.KillPID(pid)
		deadline = time.Now().Add(10 * time.Second)
		for osx.ProcessAlive(pid) && time.Now().Before(deadline) {
			time.Sleep(200 * time.Millisecond)
		}
		if osx.ProcessAlive(pid) {
			return fail("старый процесс (pid %d) не завершился", pid)
		}
	}
	if err := osx.SpawnDetached(app.ExePath(), nil); err != nil {
		return fail("не удалось запустить новый хост: %v", err)
	}
	web.NoteUpdateHelper("ok")
	app.Logf("console-restart-helper: новый хост запущен")
	return 0
}
