package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
	"github.com/zapretmanager/zmwin/internal/cli"
	"github.com/zapretmanager/zmwin/internal/core"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/web"
)

// ---- host mode resolution (1.3.5) ----
//
// The host mode decides who runs the manager: the visible console
// window ("console") or the Windows service ("service"). An explicit
// settings value wins. With no explicit value the mode is DERIVED from
// the service state, so existing installations keep behaving exactly as
// before (a registered auto-start service means service mode) and only
// new installations land in console mode — nobody is migrated silently.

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

// launchConsole is the no-arg / open entry in console mode: it runs the
// fork prompts and then hands over to the console host.
func launchConsole() error {
	f := gatherSvcFacts()
	switch consoleFork(f) {
	case forkAskRunning:
		fmt.Println("Служба Zapret Manager сейчас работает.")
		fmt.Print("Enter — открыть панель; c — перейти в режим окна (служба будет остановлена); q — выход: ")
		switch readChoice() {
		case "c":
			if err := osx.ServiceDisable(app.ServiceName); err != nil {
				return fmt.Errorf("не удалось остановить службу: %v", err)
			}
			app.Update(func(s *app.Settings) { s.HostMode = "console" })
			createShortcuts(app.ExePath(), false)
			return consoleHost()
		case "q":
			return nil
		default:
			return openPanel()
		}
	case forkAskAutoStopped:
		fmt.Println("Служба Zapret Manager установлена (автозапуск), но сейчас остановлена.")
		fmt.Print("Enter — работать в окне консоли (автозапуск службы будет выключен); s — запустить службу; q — выход: ")
		switch readChoice() {
		case "s":
			if err := osx.ServiceStart(); err != nil {
				return err
			}
			return openPanel()
		case "q":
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
	resp, err := http.Get(web.BaseURL() + "/byetube.pac")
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
		return fmt.Errorf("консоль уже запускается, но панель не ответила — смотрите %s", app.P("logs", "manager.log"))
	}
	defer osx.ReleaseConsoleMutex()

	self, _ := os.Executable()
	if !sameFile(self, app.ExePath()) {
		if err := install(); err != nil {
			return err
		}
		return osx.SpawnConsole(app.ExePath(), []string{"console"})
	}
	return runConsoleSession()
}

// runConsoleSession is the console host proper: core.Run in-process, the
// panel auto-opened, the menu in front. Every exit path — the menu
// returning, Ctrl+C, the window's X, logoff, shutdown — converges on
// finish(), which cancels the core context, waits for the full Shutdown
// and stops the AmneziaWG tunnels (core.Shutdown deliberately does not
// own tunnels; the service stops them via the SCM-driven service stop
// of each tunnel service, the console has no SCM and does it here).
func runConsoleSession() error {
	osx.SetConsoleTitle(fmt.Sprintf("Zapret Manager %s — закрытие окна останавливает всё", app.Version))
	fmt.Printf("Zapret Manager %s — режим окна консоли\n", app.Version)
	fmt.Printf("Панель: %s\nЗакрытие этого окна останавливает всё: менеджер, панель и движки.\n\n", web.BaseURL())

	app.ConsoleMode = true
	app.ToServiceHook = toServiceFromConsole
	startHostTray() // the console hosts its own tray icon (1.3.6, part D)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	runDone := make(chan struct{})
	var finishOnce sync.Once
	finish := func() {
		finishOnce.Do(func() {
			cancel()
			<-runDone
			stopConsoleTunnels()
		})
	}
	osx.SetConsoleCtrlHandler(finish)

	go func() {
		_ = core.Run(ctx)
		close(runDone)
	}()
	if err := waitPanel(15 * time.Second); err == nil {
		osx.OpenURL(web.LoginURL())
	}
	err := cli.Menu()
	fmt.Println("Останавливаем…")
	finish()
	fmt.Println("Готово — всё остановлено.")
	return err
}

func stopConsoleTunnels() {
	for _, t := range awg.Tunnels() {
		if t.Running {
			app.Logf("console exit: останавливаем туннель AmneziaWG %s", t.Name)
			if err := awg.Stop(t.Name); err != nil {
				app.Logf("console exit: туннель %s: %v", t.Name, err)
			}
		}
	}
}

// ---- console → service transition ----

// toServiceFromConsole is the menu's «Работа без окна (служба)» action:
// flip the setting FIRST (the helper's install() must resolve service
// mode), arm the detached helper with our pid, then ask the menu to
// exit — the helper starts the service only after this process is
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
// 10 seconds of grace for the orderly path (the console's menu was
// asked to exit via app.RequestExit), then TerminateProcess by design:
// a host that ignores the request must not veto its own update — the
// next boot heals the system state a hard kill leaves behind
// (running.lock). Once the old process is dead it raises a fresh
// console from the installed (already swapped-in) copy and records the
// outcome in the update marker.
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
	if err := osx.SpawnConsole(app.ExePath(), nil); err != nil {
		return fail("не удалось запустить новую консоль: %v", err)
	}
	web.NoteUpdateHelper("ok")
	app.Logf("console-restart-helper: новая консоль запущена")
	return 0
}
