// Zapret Manager for Windows — port of StressOzz Zapret Manager (OpenWrt) to Windows.
//
//	ZapretManager.exe            install/update if needed and open the panel
//	ZapretManager.exe open       open the panel in the browser
//	ZapretManager.exe menu       console menu (like `zms` on the router)
//	ZapretManager.exe status     short status
//	ZapretManager.exe install    install / update the service
//	ZapretManager.exe uninstall  remove everything
//	ZapretManager.exe run        run in the foreground (debug)
//	ZapretManager.exe service    entry point used by the Windows service
//	ZapretManager.exe restart-helper  (hidden) detached second half of a self-update
//	ZapretManager.exe console    (hidden) tray-mode host entry (respawn from the installed copy)
//	ZapretManager.exe console-restart-helper <pid>  (hidden) raise a fresh host after a self-update
//	ZapretManager.exe to-service-helper <pid>       (hidden) finish the console → service transition
//	ZapretManager.exe tray                          (hidden) tray companion in the user session (1.3.6)
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/astra"
	"github.com/zapretmanager/zmwin/internal/cli"
	"github.com/zapretmanager/zmwin/internal/core"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/web"
)

func main() {
	cmd, ok := invocationCommand(argAt(1), consoleEntry)
	if !ok {
		fmt.Fprintln(os.Stderr, "Неизвестная команда. Запустите с --help.")
		os.Exit(2)
	}
	if consoleEntry != "" {
		if code := companionControl(cmd, os.Args[min(len(os.Args), 2):]); code >= 0 {
			os.Exit(code)
		}
	}
	if cmd == "open-data-folder" {
		if err := osx.OpenDataFolder(); err != nil {
			app.Logf("open folder: %v", err)
		}
		return
	}
	if cmd == "restart-helper" {
		os.Exit(restartHelper())
	}
	if cmd == "console-restart-helper" {
		os.Exit(consoleRestartHelper(argAt(2)))
	}
	if cmd == "to-service-helper" {
		os.Exit(toServiceHelper(argAt(2)))
	}
	if cmd == "tray" {
		// The tray companion (1.3.6): user session, never elevated,
		// never a host — dispatched before any elevation logic.
		os.Exit(runTray())
	}
	if isService() || cmd == "service" {
		runService()
		return
	}
	// The exe is a GUI-subsystem binary (1.3.8): no console window can
	// ever appear. Terminal commands get the parent's console attached
	// instead — from cmd/PowerShell their output and input work as
	// before; from Explorer the attach simply fails and the launch
	// stays windowless. The hidden machinery above (helpers, tray,
	// service) has already returned and never attaches.
	if terminalCommand(cmd) {
		terminalAttached = osx.AttachParentConsole()
		if terminalAttached {
			cli.BindStdin()
		}
	}
	switch cmd {
	case "astra-check", "check-release":
		if len(os.Args) != 2 {
			fmt.Fprintln(os.Stderr, "Проверка не принимает параметры")
			os.Exit(2)
		}
		if cmd == "astra-check" {
			if err := astra.Check(context.Background()); err != nil {
				fmt.Fprintln(os.Stderr, "Ошибка локальной проверки ASTRA")
				os.Exit(1)
			}
			fmt.Println("ASTRA Native", astra.Revision, "OK (localhost, TLS 1.3)")
		} else {
			if err := web.CheckReleasePair(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println("Zapret Manager", app.Version, "+ zmc.exe OK (SHA-256, Windows x64)")
		}
		return
	case "version":
		fmt.Println("Zapret Manager for Windows", app.Version)
		return
	case "help", "h", "?":
		if consoleEntry != "" {
			fmt.Println(companionUsage)
		} else {
			fmt.Println(usage)
		}
		return
	}
	// Fast path for a plain launch (1.3.5): a host already answers, or a
	// console in this session is starting — just open the panel, with no
	// elevation and no second host. The mode does not matter here: the
	// panel is the panel whoever hosts it.
	if cmd == "" || cmd == "open" {
		if panelUp() {
			// A service host is up: make sure the tray companion shows
			// its icon in this session too (D2а). It dedupes itself by
			// mutex; in console mode the host carries its own tray.
			if osx.ServiceRunning() {
				spawnTrayCompanion()
			}
			// PanelURL, not LoginURL: this stub is unelevated and
			// cannot read the token file — LoginURL would fabricate
			// a random token and land the user on «Неверный токен»
			// (1.3.7, H1). The browser's cookie does the auth.
			osx.OpenURL(web.PanelURL())
			return
		}
		if osx.ConsoleMutexHeld() {
			if waitPanel(15*time.Second) == nil {
				osx.OpenURL(web.PanelURL())
				return
			}
			// The first host died mid-start: fall through and become it.
		}
	}
	if !osx.IsAdmin() {
		if err := osx.Elevate(os.Args[1:]); err != nil {
			fmt.Println("Нужны права администратора:", err)
			pause()
		}
		return
	}
	var err error
	switch cmd {
	case "":
		err = launch()
	case "open":
		err = openPanel()
	case "console":
		// The respawn handoff from the installed copy: be the host,
		// skipping the launch fork (the launch already decided).
		err = consoleHost()
	case "install", "update":
		err = install()
		if err == nil {
			if hostMode() == "console" {
				fmt.Println("Готово. Режим — трей: программа работает в значке у часов, без окна.")
			} else {
				fmt.Println("Готово. Панель:", web.BaseURL())
			}
		}
	case "uninstall":
		err = uninstall()
	case "run":
		err = runForeground()
	case "menu":
		err = cli.Menu()
	case "status":
		err = cli.Status()
	default:
		fmt.Println(usage)
		return
	}
	if err != nil {
		fmt.Println("ОШИБКА:", err)
		pause()
		os.Exit(1)
	}
}

// terminalAttached records whether this process attached to a parent
// console at startup (1.3.8). Interactive prompts — the launch fork —
// are only shown when it is set; a windowless launch takes the fork's
// Enter defaults on its own and logs that it did.
var terminalAttached bool

// terminalCommand reports whether a command is a terminal tool whose
// input/output belongs in the user's terminal (1.3.8). The hidden
// machinery — the tray companion, the service entry, the tray-mode
// host itself and the detached update/transition helpers — must never
// attach to a console: it either has none or would inherit one it must
// not surface in. Pure — unit-tested.
func terminalCommand(cmd string) bool {
	switch cmd {
	case "tray", "service", "console",
		"restart-helper", "console-restart-helper", "to-service-helper":
		return false
	}
	return true
}

var usage = `Zapret Manager for Windows ` + app.Version + `
  (без аргументов)  установить/обновить и открыть панель
  open              открыть веб-панель
  menu              консольное меню
  astra-check       проверить ASTRA локально без установки
  check-release     проверить комплектный zmc.exe без установки
  status            состояние
  install|update    установить или обновить службу
  uninstall         удалить всё и вернуть систему как было
  run               запустить в консоли (отладка)`

func pause() {
	fmt.Print("\nНажмите Enter…")
	_, _ = fmt.Scanln()
}

// argAt returns os.Args[i] or "" — the hidden helpers take their target
// pid as the second argument.
func argAt(i int) string {
	if len(os.Args) > i {
		return os.Args[i]
	}
	return ""
}

// trayMinVersion is the first version whose exe knows the hidden
// `tray` command (1.3.6). Spawning an OLDER installed copy with an
// unknown command does not give an icon — the old launcher elevates
// and prints its usage text instead (a UAC prompt out of nowhere).
// The spawn is gated on the installed-version record; no record
// (a pre-1.3.4 install) means no spawn — the service-side spawn and
// the logon entry cover those installs once they update.
func trayCompanionSupported(installed string, known bool) bool {
	return known && !app.NewerVersion("1.3.6", installed)
}

// spawnTrayCompanion starts the detached, unelevated tray companion
// from the installed copy. Best-effort: the icon is a convenience, a
// failure here must never break the launch.
func spawnTrayCompanion() {
	if v, ok := app.ReadInstalledVersion(); !trayCompanionSupported(v, ok) {
		return
	}
	exe := app.ExePath()
	if !app.Exists(exe) {
		return
	}
	c := exec.Command(exe, "tray")
	osx.Detach(c)
	_ = c.Start()
}

func runForeground() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if osx.ServiceRunning() {
		return fmt.Errorf("служба уже работает — сначала остановите её (sc stop %s)", app.ServiceName)
	}
	fmt.Printf("Zapret Manager %s — панель %s (Ctrl+C — выход)\n", app.Version, web.LoginURL())
	return core.Run(ctx)
}

// install copies the exe into the data folder, registers the service and shortcuts.
func install() error {
	if err := app.InitializeUIMode(); err != nil {
		return err
	}
	app.EnsureDirs()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dst := app.ExePath()
	same := false
	if a, err1 := filepath.Abs(self); err1 == nil {
		if b, err2 := filepath.Abs(dst); err2 == nil && strings.EqualFold(a, b) {
			same = true
		}
	}
	if !same {
		// The downgrade gate lives here, in the single funnel every path
		// goes through (launch, open on a stopped service, the install
		// command): an older exe started by hand must not reinstall itself
		// over a newer installed copy — that was the self-update loop.
		if v, ok := app.ReadInstalledVersion(); ok && !shouldInstall(app.Version, v, osx.ServiceInstalled()) {
			fmt.Printf("==> Запущена версия %s, а установлена новее (%s) — копирование пропущено, чтобы не откатить обновление\n", app.Version, v)
		} else {
			fmt.Println("==> Копируем программу в", app.Base)
			if err := osx.ServiceStop(); err != nil {
				return fmt.Errorf("не удалось остановить службу перед заменой файла: %w", err)
			}
			if err := copyFile(self, dst); err != nil {
				return fmt.Errorf("не удалось скопировать: %v", err)
			}
		}
	}
	if hostMode() == "console" {
		// Console mode (1.3.5): no service is registered or started. A
		// service left over from a service-mode era is stopped and put
		// to manual start, so a reboot cannot raise an invisible second
		// host behind the console's back.
		if osx.ServiceInstalled() {
			fmt.Println("==> Режим трея: служба переводится в ручной запуск")
			if err := osx.ServiceDisable(app.ServiceName); err != nil {
				return err
			}
		}
		createShortcuts(dst, false)
		osx.NotifyIconRefresh(dst) // 1.3.16: the shell must re-read the (possibly new) exe art
		// Console mode: no logon tray companion (the console hosts its
		// own tray); drop a Run entry a service era may have left.
		_ = osx.TrayRunRemove()
		return nil
	}
	if !osx.ServiceInstalled() {
		fmt.Println("==> Регистрируем службу", app.ServiceName)
	}
	// Called unconditionally: for an existing service ServiceInstall
	// verifies (and repairs) the registered binary path.
	if err := osx.ServiceInstall(dst); err != nil {
		return err
	}
	// A service that spent time in console mode sits on manual start:
	// service mode means automatic, so restore it (ServiceInstall alone
	// does not touch an existing service's start type).
	if err := osx.ServiceSetAutomatic(app.ServiceName); err != nil {
		return err
	}
	if !osx.ServiceRunning() {
		fmt.Println("==> Запускаем службу")
		if err := osx.ServiceStart(); err != nil {
			return err
		}
	}
	createShortcuts(dst, true)
	osx.NotifyIconRefresh(dst) // 1.3.16: the shell must re-read the (possibly new) exe art
	// Service mode: the tray companion starts at logon (1.3.6). The
	// entry goes under the interactive user's hive (Р-14) — install()
	// runs elevated and its own HKCU may be the UAC confirmer's.
	if err := osx.TrayRunSet(dst); err != nil {
		app.Logf("install: запись автозапуска трея не удалась: %v", err)
	}
	return waitPanel(20 * time.Second)
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := os.WriteFile(tmp, b, 0o755); err != nil {
		return err
	}
	_ = os.Remove(dst + ".old")
	if app.Exists(dst) {
		if err := os.Rename(dst, dst+".old"); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dst)
}

// createShortcuts writes the desktop / start-menu shortcuts. Their
// argument follows the mode (1.3.5): in service mode the shortcut only
// opens the panel ('open'); in tray mode it carries NO argument —
// clicking it must raise the host (the tray icon) itself, and 'open'
// semantics (panel only) would silently do nothing visible while no
// host runs. The shortcut's icon comes from the exe's own resource,
// so a self-update that swaps the exe refreshes the shortcut art by
// itself — once the shell's icon cache is told (1.3.16:
// osx.NotifyIconRefresh after install, osx.RefreshIconCacheOnce in
// the tray; without the tell, Win10's cache kept serving the generic
// placeholder it memorised for this path in the pre-icon era).
func createShortcuts(target string, withOpen bool) {
	args := ""
	if withOpen {
		args = "open"
	}
	iconLocation := target + ",0"
	if !app.Dev {
		if location, err := osx.ShortcutIconLocation(target, app.S().AppIcon); err == nil {
			iconLocation = location
		} else {
			app.Logf("shortcut icon: %v", err)
		}
	}
	ps := `$w=New-Object -ComObject WScript.Shell; foreach($d in @([Environment]::GetFolderPath('CommonDesktopDirectory'), (Join-Path $env:ProgramData 'Microsoft\Windows\Start Menu\Programs'))){ ` +
		`$s=$w.CreateShortcut((Join-Path $d 'Zapret Manager.lnk')); $s.TargetPath=` + osx.PSQuote(target) + `; $s.Arguments=` + osx.PSQuote(args) + `; ` +
		`$s.WorkingDirectory=` + osx.PSQuote(app.Base) + `; $s.IconLocation=` + osx.PSQuote(iconLocation) + `; $s.Description='Zapret Manager — обход DPI'; $s.Save() }`
	_, _ = osx.PS(nil, 30*time.Second, ps)
}

func waitPanel(d time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	client := &http.Client{
		Timeout:       800 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if err := waitPanelReady(ctx, client, web.BaseURL()+"/byetube.pac", 400*time.Millisecond); err != nil {
		return fmt.Errorf("панель не ответила на %s — смотрите %s: %w", web.BaseURL(), app.P("logs", "manager.log"), err)
	}
	return nil
}

func launch() error {
	fmt.Println("Zapret Manager for Windows", app.Version)
	if hostMode() == "console" {
		return launchConsole()
	}
	self, _ := os.Executable()
	needUpdate := !osx.ServiceInstalled() || !sameFile(self, app.ExePath())
	if needUpdate || !osx.ServiceRunning() {
		if err := install(); err != nil {
			return err
		}
	}
	return openPanel()
}

// shouldInstall decides whether the launched exe may replace the installed
// copy. A launched file is a legitimate upgrade channel, so a NEWER file
// installs — but an OLDER one must never silently roll the installation
// back. Equal versions install (a same-version reinstall is a repair).
func shouldInstall(launched, installed string, serviceExists bool) bool {
	if !serviceExists || installed == "" {
		return true
	}
	return !app.NewerVersion(installed, launched)
}

func sameFile(a, b string) bool {
	ia, err1 := os.Stat(a)
	ib, err2 := os.Stat(b)
	if err1 != nil || err2 != nil {
		return false
	}
	if os.SameFile(ia, ib) {
		return true
	}
	return ia.Size() == ib.Size() && ia.ModTime().Equal(ib.ModTime())
}

func openPanel() error {
	// In console mode `open` is the launch itself (1.3.5): there is no
	// service to start behind the user's back, and with no host running
	// "open the panel" can only mean "become the host". A service that
	// IS running keeps the classic path even when the derived mode says
	// console (a manual-start service someone launched by hand) — the
	// fork's Enter answer lands here and must not ask twice.
	if hostMode() == "console" && !osx.ServiceRunning() {
		return launchConsole()
	}
	if !osx.ServiceRunning() && !app.Dev {
		if err := install(); err != nil {
			return err
		}
	}
	if err := waitPanel(15 * time.Second); err != nil {
		return err
	}
	fmt.Println("Открываем панель:", web.BaseURL())
	osx.OpenURL(web.LoginURL())
	return nil
}

func uninstall() error {
	fmt.Print("Удалить Zapret Manager, все компоненты и настройки? Введите «да»: ")
	var ans string
	_, _ = fmt.Scanln(&ans)
	if !strings.EqualFold(strings.TrimSpace(ans), "да") && !strings.EqualFold(strings.TrimSpace(ans), "yes") {
		fmt.Println("Отменено")
		return nil
	}
	if err := cli.Uninstall(); err != nil {
		return fmt.Errorf("удаление не подтверждено; автоматическое частичное удаление не выполнялось: %w", err)
	}
	fmt.Println("Фоновая задача очистки завершилась по отчёту приложения. Окончательное удаление службы и файлов не подтверждено.")
	return nil
}
