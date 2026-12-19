package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
	"github.com/zapretmanager/zmwin/internal/byetube"
	"github.com/zapretmanager/zmwin/internal/doh"
	"github.com/zapretmanager/zmwin/internal/hosts"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/routing"
	"github.com/zapretmanager/zmwin/internal/tg"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

var portRx = regexp.MustCompile(`^[0-9]{1,5}(-[0-9]{1,5})?$`)

// DefaultHostsBlocks — what the router's full install adds to hosts.
var DefaultHostsBlocks = strings.Fields("ai instagram ntc librusec telegram twitch scell spotify rutor")

// FullReinstall: remove → install → v7 → hosts presets → game Gv1 (TUI menu item "f").
func FullReinstall(j *app.Job) error {
	if zapret.Installed() {
		if err := zapret.Remove(j); err != nil {
			return err
		}
	}
	if err := zapret.Install(j); err != nil {
		return err
	}
	zapret.Mu.Lock()
	defer zapret.Mu.Unlock()
	if zapret.Guard() == nil {
		j.Say("==> Применяем базовую стратегию v7")
		if err := zapret.SetV(7); err != nil {
			j.Say("!! %v", err)
		}
	}
	j.Say("==> Добавляем домены в hosts")
	if err := hosts.AddBlocks(DefaultHostsBlocks); err != nil {
		j.Say("!! %v", err)
	}
	if zapret.Guard() == nil {
		j.Say("==> Настраиваем игровую стратегию Gv1")
		if err := zapret.SetGame("Gv1"); err != nil {
			j.Say("!! %v", err)
		}
	}
	j.Say("==> Готово, Zapret установлен и настроен")
	return nil
}

type VerItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed string `json:"installed"`
	Latest    string `json:"latest"`
	Newer     bool   `json:"newer"`
}

var (
	verMu    sync.Mutex
	verCache []VerItem
	verAt    time.Time
)

// Versions compares installed components with their latest GitHub releases (router: versions).
func Versions(refresh bool) M {
	verMu.Lock()
	defer verMu.Unlock()
	if refresh || time.Since(verAt) > 6*time.Hour || verCache == nil {
		s := app.S()
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		type src struct{ id, name, inst, repo string }
		bt := byetube.Status()
		rt := routing.Status()
		list := []src{
			{"zapret", "Zapret (winws)", s.ZapretVersion, "bol-van/zapret"},
			{"zapret2", "Zapret2 (winws2)", s.Zapret2Version, "bol-van/zapret2"},
			{"mihomo", "Mihomo", rt.Config.Version, "MetaCubeX/mihomo"},
			{"byedpi", "ByeDPI", bt.Config.Version, "hufrea/byedpi"},
		}
		for _, t := range tg.Status() {
			list = append(list, src{"tg-" + t.ID, t.Title, t.Config.Version, map[string]string{"go": "d0mhate/-tg-ws-proxy-Manager-go", "rs": "valnesfjord/tg-ws-proxy-rs"}[t.ID]})
		}
		var out []VerItem
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, x := range list {
			wg.Add(1)
			go func(x src) {
				defer wg.Done()
				lt := app.LatestTag(ctx, x.repo)
				it := VerItem{ID: x.id, Name: x.name, Installed: strings.TrimPrefix(x.inst, "v"), Latest: strings.TrimPrefix(lt, "v")}
				it.Newer = it.Installed != "" && it.Latest != "" && it.Installed != it.Latest
				mu.Lock()
				out = append(out, it)
				mu.Unlock()
			}(x)
		}
		wg.Wait()
		order := map[string]int{}
		for i, x := range list {
			order[x.name] = i
		}
		for i := 1; i < len(out); i++ {
			for k := i; k > 0 && order[out[k].Name] < order[out[k-1].Name]; k-- {
				out[k], out[k-1] = out[k-1], out[k]
			}
		}
		si := SelfCheck(true)
		out = append([]VerItem{{ID: "self", Name: "Zapret Manager", Installed: app.Version, Latest: si.Latest, Newer: si.Newer}}, out...)
		verCache, verAt = out, time.Now()
	}
	return M{"items": verCache, "ts": verAt.Unix()}
}

// reapplyAll brings every component back to its saved configuration —
// the boot sequence of core, reused after «Всё напрямую» is switched off
// and after a backup restore (web cannot call core: core imports web).
func reapplyAll(j *app.Job) {
	// Rebuild routing policy before restoring either Zapret process.
	if err := doh.Apply(); err != nil {
		j.Say("!! DoH: %v", err)
	}
	tg.Boot()
	byetube.Boot()
	if err := routing.Restart(); err != nil {
		j.Say("!! Маршрутизация/Zapret: %v", err)
	}
}

// DirectSet toggles the global «Всё напрямую» mode (router 5.071): every
// circumvention component stops and DNS returns to normal, but no setting
// is reset — switching the mode off restores the previous state. AmneziaWG
// tunnels are stopped too and, like at service start, are NOT restarted
// automatically (the user starts tunnels by hand).
func DirectSet(j *app.Job, on bool) error {
	if on == app.S().DirectAll {
		j.Say("==> Режим «Всё напрямую» уже %s", map[bool]string{true: "включён", false: "выключен"}[on])
		return nil
	}
	if on {
		j.Say("==> Включаем «Всё напрямую»: останавливаем все компоненты обхода")
		app.Update(func(s *app.Settings) { s.DirectAll = true })
		// The module guards engage with the flag: Restart/Apply now only stop.
		_ = zapret.Restart()
		_ = zapret.Restart2()
		_ = doh.Apply()
		routing.Stop()
		byetube.Shutdown() // PAC off; the process is stopped by StopAll below
		tg.StopAll()
		for _, t := range awg.Tunnels() {
			if t.Running {
				_ = awg.Stop(t.Name)
			}
		}
		osx.StopAll()
		j.Say("==> Готово: весь трафик идёт напрямую. Настройки компонентов сохранены — выключение режима вернёт всё как было")
		return nil
	}
	j.Say("==> Выключаем «Всё напрямую»: возвращаем компоненты в работу")
	app.Update(func(s *app.Settings) { s.DirectAll = false })
	reapplyAll(j)
	j.Say("==> Готово. Туннели AmneziaWG при необходимости запустите вручную")
	return nil
}

// UninstallAll reports the in-process cleanup and preparation of a deferred
// removal, not completion of service/file deletion (the host is still alive).
func UninstallAll(j *app.Job) error {
	var base string
	if !app.Dev {
		if !app.ServiceMode && !app.ConsoleMode {
			return fmt.Errorf("удаление доступно из работающей службы или хоста трея; отладочный запуск не поддерживается")
		}
		var err error
		base, err = uninstallBase()
		if err != nil {
			return err
		}
	}
	if label, busy := app.BusyJob(j.Name); busy {
		return fmt.Errorf("перед удалением дождитесь завершения задачи «%s»", label)
	}

	steps := []uninstallStep{
		{"Останавливаем маршрутизацию и прокси", func() error {
			names := []string{"mihomo", "byedpi", "byedpi-test", zapret.ProcName, zapret.Proc2Name}
			for _, v := range tg.Variants {
				names = append(names, "tg-"+v.ID)
			}
			var stops []uninstallStep
			for _, name := range names {
				name := name
				stops = append(stops, uninstallStep{name, func() error { return osx.ProcStopChecked(name) }})
			}
			if err := runUninstallSteps(j.Ctx(), j.Say, stops); err != nil {
				return err
			}
			routing.Stop() // legacy orphan sweep is best-effort
			tg.StopAll()
			osx.StopAll()
			return nil
		}},
		{"Останавливаем туннели AmneziaWG", func() error {
			return uninstallAWGTunnels(j)
		}},
		{"Возвращаем PAC и DNS адаптеров", func() error {
			byetube.Shutdown()
			// These existing APIs do not expose every restore failure.
			j.Say("!! Восстановление PAC/DNS выполняется существующими процедурами; все изменения системы не подтверждены")
			return doh.Enable(false)
		}},
		{"Убираем правила брандмауэра", func() error {
			_, err := osx.PS(j.Ctx(), 60*time.Second, uninstallFirewallScript)
			return err
		}},
		{"Убираем ярлыки", func() error {
			return removeShortcutChecked(j.Ctx())
		}},
		{"Убираем запись автозапуска трея", func() error {
			err := osx.TrayRunRemove()
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}},
	}
	if err := runUninstallSteps(j.Ctx(), j.Say, steps); err != nil {
		return fmt.Errorf("очистка завершилась с ошибками; удаление службы и файлов не запланировано: %w", err)
	}

	// Do not attempt to unload the driver if the checked process stops failed.
	if err := runUninstallSteps(j.Ctx(), j.Say, []uninstallStep{
		{"Выгружаем WinDivert", func() error {
			_, err := osx.PS(j.Ctx(), 45*time.Second, uninstallDriverScript)
			return err
		}},
	}); err != nil {
		return fmt.Errorf("отложенное удаление не запланировано: %w", err)
	}
	j.Say("!! Остановка неучтённых процессов существующими процедурами не имеет полного подтверждения")
	if app.Dev {
		j.Say("==> Проверяемые шаги очистки выполнены в режиме разработки; служба и файлы не удаляются")
		return nil
	}
	if label, busy := app.BusyJob(j.Name); busy {
		return fmt.Errorf("удаление службы и файлов не запланировано: выполняется задача «%s»", label)
	}
	if err := j.Ctx().Err(); err != nil {
		return err
	}
	consolePathMu.Lock()
	cliErr := osx.UninstallOwnedConsole()
	consolePathMu.Unlock()
	if err := cliErr; err != nil {
		return fmt.Errorf("удаление службы и файлов не запланировано: не удалось безопасно удалить CLI: %w", err)
	}
	if err := j.Ctx().Err(); err != nil {
		return err
	}
	if err := prepareDeferredUninstall(j, base); err != nil {
		return fmt.Errorf("очистка выполнена в пределах доступных проверок, отложенное удаление не запланировано: %w", err)
	}
	j.Say("==> Проверяемые шаги очистки выполнены; помощник подготовлен. Остановка хоста и удаление службы/файлов отложены и пока не подтверждены")
	// Cancellation after helper creation must still fail the job, so
	// the helper cannot receive the grant for a cancelled operation.
	return j.Ctx().Err()
}

// Check ownership before any cleanup. An unrelated foreground binary or a
// stale service path must not initiate removal of the installation directory.
func uninstallBase() (string, error) {
	base, err := filepath.Abs(app.Base)
	if err != nil {
		return "", err
	}
	if base == filepath.VolumeName(base)+string(os.PathSeparator) {
		return "", fmt.Errorf("не подтверждён каталог установленного приложения")
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	active, err := os.Stat(self)
	if err != nil {
		return "", err
	}
	installed, err := os.Stat(app.ExePath())
	if err != nil {
		return "", err
	}
	if !os.SameFile(active, installed) {
		return "", fmt.Errorf("хост запущен не из установленного файла")
	}
	return base, nil
}

func uninstallAWGTunnels(j *app.Job) error {
	var owned []string
	for _, tunnel := range awg.Tunnels() {
		owned = append(owned, tunnel.Name)
	}
	registered := func() ([]string, error) {
		if app.Dev {
			return awg.RunningTunnelNames(awg.Tunnels()), nil
		}
		if len(owned) == 0 {
			return nil, nil
		}
		out, err := osx.PS(j.Ctx(), 20*time.Second, uninstallTunnelServicesScript)
		if err != nil {
			return nil, err
		}
		return registeredUninstallTunnels(owned, out), nil
	}
	names, err := registered()
	if err != nil {
		return err
	}
	var stops []uninstallStep
	for _, name := range names {
		name := name
		stops = append(stops, uninstallStep{name, func() error { return awg.Stop(name) }})
	}
	if err := runUninstallSteps(j.Ctx(), j.Say, stops); err != nil {
		return err
	}
	left, err := registered()
	if err != nil {
		return err
	}
	if len(left) != 0 {
		return fmt.Errorf("службы туннелей остались зарегистрированы: %v", left)
	}
	return nil
}

// prepareDeferredUninstall starts a worker that is inert until the successful
// completion of this exact job has been observed. It never waits for the SCM
// to stop its own service from within that service's job.
func prepareDeferredUninstall(j *app.Job, base string) error {
	log, err := os.CreateTemp("", "zapret-manager-uninstall-*.log")
	if err != nil {
		return err
	}
	logPath := log.Name()
	// A temporary directory on another volume is also outside the base.
	if strings.EqualFold(filepath.VolumeName(base), filepath.VolumeName(logPath)) {
		rel, err := filepath.Rel(base, logPath)
		if err != nil || rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))) {
			log.Close()
			return fmt.Errorf("журнал отложенного удаления должен находиться вне каталога приложения")
		}
	}

	serviceMode := app.ServiceMode
	script := deferredUninstallScript(base, app.ServiceName, os.Getpid(), serviceMode)
	cmd := exec.Command("powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodeUninstallScript(script))
	osx.Detach(cmd)
	cmd.Stdout, cmd.Stderr = log, log
	input, err := cmd.StdinPipe()
	if err != nil {
		log.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		log.Close()
		return err
	}
	log.Close() // the worker owns its inherited output handles
	j.Say("==> Отдельный журнал отложенного удаления: %s", logPath)

	go func() {
		// Wait for job.finish, then allow status clients a grace period.
		// A client that loses the connection still cannot infer final success.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := armDeferredUninstall(ctx, func() uninstallJobState {
			if app.GetJob(j.Name) != j {
				return uninstallJobState{}
			}
			st := app.JobState(j.Name)
			if app.GetJob(j.Name) != j {
				return uninstallJobState{}
			}
			return uninstallJobState{exists: st.Exists, running: st.Running, failed: st.Failed || st.Interrupted, ended: st.Ended != 0}
		}, 100*time.Millisecond, 3*time.Second, func() error {
			if label, busy := app.BusyJob(j.Name); busy {
				return fmt.Errorf("выполняется задача «%s»", label)
			}
			_, err := io.WriteString(input, "uninstall-confirmed\n")
			if err != nil {
				return err
			}
			if err := input.Close(); err != nil {
				return err
			}
			// The external worker requests SCM stop and checks the result.
			// Only a tray host uses the in-process orderly exit flag.
			if !serviceMode {
				app.RequestExit()
			}
			return nil
		})
		_ = input.Close() // EOF without the grant makes the worker exit harmlessly.
		if err != nil {
			app.Logf("отложенное удаление: %v; журнал %s", err, logPath)
			appendUninstallLog(logPath, err)
		}
		if err := cmd.Wait(); err != nil {
			app.Logf("помощник удаления: %v; журнал %s", err, logPath)
		}
	}()
	return nil
}

// RemoveShortcut remains a best-effort compatibility wrapper for callers
// outside the uninstall job. The job uses the checked version.
func RemoveShortcut() {
	if err := removeShortcutChecked(context.Background()); err != nil {
		app.Logf("удаление ярлыков: %v", err)
	}
}

func removeShortcutChecked(ctx context.Context) error {
	_, err := osx.PS(ctx, 20*time.Second, uninstallShortcutsScript)
	return err
}
