package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/astra"
	"github.com/zapretmanager/zmwin/internal/awg"
	"github.com/zapretmanager/zmwin/internal/byetube"
	"github.com/zapretmanager/zmwin/internal/doh"
	"github.com/zapretmanager/zmwin/internal/evade"
	"github.com/zapretmanager/zmwin/internal/hosts"
	"github.com/zapretmanager/zmwin/internal/monitor"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/routing"
	"github.com/zapretmanager/zmwin/internal/sysinfo"
	"github.com/zapretmanager/zmwin/internal/tg"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

type M = map[string]any

// job starts a background job and returns its handle for the UI to tail.
func job(ctx context.Context, name, label string, fn func(j *app.Job) error) (any, error) {
	if err := app.StartJobContext(ctx, name, label, fn); err != nil {
		return nil, fmt.Errorf("«%s» уже выполняется — дождитесь окончания", label)
	}
	return M{"job": name}, nil
}

// awgMutation starts a panel operation with the same guard as automatic repair.
// A cancelled manual operation must never journal success.
func awgMutation(ctx context.Context, label string, run func(*app.Job) error) (any, error) {
	id, err := app.StartGroupedJobContext(ctx, awg.MutationJob, label, func(j *app.Job) error {
		if err := j.Ctx().Err(); err != nil {
			return err
		}
		j.Say("==> %s", label)
		if err := run(j); err != nil {
			return err
		}
		return j.Ctx().Err()
	})
	if err != nil {
		return nil, fmt.Errorf("«%s» уже выполняется — дождитесь окончания", label)
	}
	return M{"job": id}, nil
}

var once sync.Once

func registerAll() {
	once.Do(func() {
		register()
		registerSkin()
		registerStylePresets()
		registerAppIcon()
		registerCustomIcon()
		registerSystemExtras()
		registerConsoleAccess()
		registerConsolePath()
	})
}

func register() {
	// ---------- common ----------
	reg("monitor_snapshot", func(ctx context.Context, a Args) (any, error) {
		return monitor.Read(), nil
	})
	reg("ping_overlay_probe", func(ctx context.Context, a Args) (any, error) {
		target := strings.TrimSpace(a.S("target"))
		cfg := app.PingOverlay{Target: target, Size: 18}
		if err := cfg.Validate(); err != nil {
			return nil, err
		}
		probe, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		ms, err := osx.PingHost(probe, target)
		if err != nil {
			return M{"ping_ms": nil}, nil
		}
		return M{"ping_ms": ms}, nil
	})
	reg("ping_overlay_get", func(ctx context.Context, a Args) (any, error) {
		return app.S().PingOverlay.Normalized(), nil
	})
	reg("ping_overlay_preview", func(ctx context.Context, a Args) (any, error) {
		return nil, app.PreviewPingPosition(app.PingPosition{X: a.I("x"), Y: a.I("y")})
	})
	reg("ping_overlay_set", func(ctx context.Context, a Args) (any, error) {
		p := app.PingOverlay{Screen: a.S("screen"), Opacity: a.I("opacity"), Enabled: a.B("enabled"), Mode: a.S("mode"), Transparent: a.B("transparent"), VPNPanel: a.B("vpn_panel"), Target: strings.TrimSpace(a.S("target")), Font: a.S("font"), Size: a.I("size"), X: a.I("x"), Y: a.I("y")}
		if err := p.Validate(); err != nil {
			return nil, err
		}
		p = p.Normalized()
		if _, err := app.UpdateChecked(func(s *app.Settings) { s.PingOverlay = p }); err != nil {
			return nil, err
		}
		app.ClearPingPositionPreview()
		return p, nil
	})
	reg("status", func(ctx context.Context, a Args) (any, error) { return Dashboard(), nil })
	reg("ui_mode_set", func(ctx context.Context, a Args) (any, error) {
		mode := a.S("mode")
		if err := app.SetUIMode(mode); err != nil {
			return nil, err
		}
		return M{"ui_mode": mode}, nil
	})
	// Part C (1.3.6): the panel's own off switch — answers at once, the
	// host stops in the background (see shutdown.go).
	reg("app_shutdown", func(ctx context.Context, a Args) (any, error) {
		ShutdownAll()
		return M{"ok": true}, nil
	})
	// The tray mode → service transition (1.3.8): until 1.3.7 this was
	// the console window menu's «Работа без окна (служба)» item; the
	// window is gone, so the panel's «Режим работы» card calls the same
	// hook the menu did. The hook is registered by the tray-mode host
	// itself, so the action exists exactly when the transition does.
	reg("host_to_service", func(ctx context.Context, a Args) (any, error) {
		if app.ToServiceHook == nil {
			return nil, fmt.Errorf("переход в режим службы недоступен в этом запуске")
		}
		if err := app.ToServiceHook(); err != nil {
			return nil, err
		}
		return M{"ok": true}, nil
	})
	reg("sysinfo", func(ctx context.Context, a Args) (any, error) { return sysinfo.Get(), nil })
	reg("job_status", func(ctx context.Context, a Args) (any, error) { return app.JobState(a.S("job")), nil })
	reg("log_tail", func(ctx context.Context, a Args) (any, error) {
		return M{"lines": app.JobLog(a.S("job"), a.I("from")), "state": app.JobState(a.S("job"))}, nil
	})
	reg("jobs_running", func(ctx context.Context, a Args) (any, error) { return app.RunningJobs(), nil })
	reg("jobs_cancel", func(ctx context.Context, a Args) (any, error) { return M{"ok": app.CancelJob(a.S("job"))}, nil })
	reg("proc_log", func(ctx context.Context, a Args) (any, error) {
		n := a.S("name")
		if n == "manager" {
			return M{"lines": app.TailFile(app.P("logs", "manager.log"), 300)}, nil
		}
		return M{"lines": osx.TailLog(n, 300)}, nil
	})
	reg("ui_theme_set", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		if err := setAppearanceThemeExpected(a.S("theme"), expected); err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"appearance": snap}, nil
	})
	registerAppearanceReset()
	reg("ui_appearance_set", func(ctx context.Context, a Args) (any, error) {
		var palette app.ThemePalette
		if err := a.Into("palette", &palette); err != nil {
			return nil, fmt.Errorf("неверные настройки цветов")
		}
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		if err := setAppearanceExpected(a.S("theme"), palette, expected); err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"appearance": snap}, nil
	})
	reg("ui_startup_background_get", func(ctx context.Context, a Args) (any, error) {
		return M{"extension": currentStartupImageExtension()}, nil
	})
	reg("ui_startup_background_set", func(ctx context.Context, a Args) (any, error) {
		if err := setStartupImage(a.S("data"), appearanceExpected(a)); err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"appearance": snap, "extension": currentStartupImageExtension()}, nil
	})
	reg("ui_startup_background_url_set", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		source := strings.TrimSpace(a.S("url"))
		if source == "" {
			return nil, fmt.Errorf("вставьте прямую ссылку на картинку PNG, JPEG, GIF или WebP")
		}
		return job(ctx, "startup_wallpaper_url", "Загрузка обоев экрана загрузки", func(j *app.Job) error {
			j.Say("==> Скачиваем файл по ссылке")
			data, err := downloadAppearanceMedia(source, true)
			if err != nil {
				return err
			}
			ext := appearanceMediaExt(data)
			if !startupImageType(ext) {
				return fmt.Errorf("по ссылке должна быть картинка PNG, JPEG, GIF или WebP")
			}
			if err := setStartupImage("data:image/"+ext+";base64,"+base64.StdEncoding.EncodeToString(data), expected); err != nil {
				return markAppearanceJobConflict(j, err)
			}
			j.Say("==> Обои сохранены на компьютере и будут доступны без интернета")
			return nil
		})
	})
	reg("ui_background_set", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := setAppearanceMediaExpected(a.S("data"), expected); err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"appearance": snap}, nil
	})
	reg("ui_background_url_set", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		source := strings.TrimSpace(a.S("url"))
		if source == "" {
			return nil, fmt.Errorf("вставьте прямую ссылку на файл GIF, фото или видео")
		}
		return job(ctx, "appearance_media_url", "Загрузка фонового файла", func(j *app.Job) error {
			j.Say("==> Скачиваем файл по ссылке")
			data, err := downloadAppearanceMedia(source, true)
			if err != nil {
				return err
			}
			if err := setAppearanceMediaExpected("data:application/octet-stream;base64,"+base64.StdEncoding.EncodeToString(data), expected); err != nil {
				return markAppearanceJobConflict(j, err)
			}
			j.Say("==> Файл сохранён на компьютере и будет доступен без интернета")
			return nil
		})
	})

	// ---------- адаптивное ядро (docs/adaptive-core.md) ----------
	// Диагностика: почему хост недоступен и что с этим делать, вместо перебора пресетов.
	reg("evade_probe", func(ctx context.Context, a Args) (any, error) {
		var hosts []string
		if err := a.Into("hosts", &hosts); err != nil {
			return nil, fmt.Errorf("нужен список хостов")
		}
		if len(hosts) == 0 {
			return nil, fmt.Errorf("укажите хотя бы один хост")
		}
		if len(hosts) > 8 {
			hosts = hosts[:8]
		}
		opt := evade.DefaultOptions()
		opt.CheckWhitelist = a.B("whitelist")
		verds := evade.Scan(ctx, hosts, opt, nil)
		model := evade.DefaultModel()
		seed := time.Now().UnixNano()
		items := make([]M, 0, len(verds))
		for _, v := range verds {
			it := M{"host": v.Host, "class": v.Class, "plan": v.Plan, "fallback": v.Fallback,
				"reason": v.Reason, "confidence": v.Confidence, "evidence": v.Evidence}
			// Кандидат-стратегия: рандомизированный блок в формате strategy.txt.
			var body []string
			if v.Plan == evade.PlanDesync {
				body = zapret.RandomBody(seed)
				it["strategy"] = body
			}
			// Модель проверяет решение правил тем же вектором признаков (200 нс, без аллокаций).
			if model != nil {
				sp := evade.ParamsFromBody(body)
				label, conf := model.Predict(evade.FeaturesOf(v.Evidence, sp))
				it["model"] = M{"class": evade.ClassOf(label), "confidence": conf}
				if evade.ClassOf(label) != v.Class {
					it["model_note"] = "модель расходится с правилами — приоритет у правил"
				}
			}
			items = append(items, it)
		}
		return M{"items": items}, nil
	})
	// Состояние встроенной модели: сколько данных, какая точность.
	reg("evade_model", func(ctx context.Context, a Args) (any, error) {
		m := evade.DefaultModel()
		if m == nil {
			return M{"loaded": false}, nil
		}
		return M{"loaded": true, "meta": m.Meta, "features": evade.NumFeatures,
			"hidden": evade.HiddenUnits, "classes": evade.NumClasses}, nil
	})
	// Детерминированный пример рандомизированной стратегии (для панели и воспроизводимости).
	reg("evade_strategy", func(ctx context.Context, a Args) (any, error) {
		seed := int64(a.I("seed"))
		body := zapret.RandomBody(seed)
		if err := zapret.ValidateBody(body); err != nil {
			return nil, err
		}
		return M{"seed": seed, "lines": body}, nil
	})

	// ---------- Zapret ----------
	reg("zapret_status", func(ctx context.Context, a Args) (any, error) { return zapret.GetStatus(), nil })
	reg("zapret_action", func(ctx context.Context, a Args) (any, error) {
		switch a.S("action") {
		case "install", "update":
			return job(ctx, "install_zapret", "Установка Zapret", zapret.Install)
		case "defender_allow":
			return job(ctx, "defender_allow_zapret", "Исключение Защитника и установка Zapret", zapret.DefenderAllowAndInstall)
		case "full":
			_ = app.AutoBackup("перед полной переустановкой Zapret") // П11: автобэкап перед рискованным действием
			return job(ctx, "install_zapret", "Полная переустановка Zapret", FullReinstall)
		case "remove":
			_ = app.AutoBackup("перед удалением Zapret")
			return job(ctx, "remove_zapret", "Удаление Zapret", zapret.Remove)
		case "start":
			return nil, zapret.SetEnabled(true)
		case "stop":
			return nil, zapret.SetEnabled(false)
		case "restart":
			return nil, zapret.Restart()
		}
		return nil, fmt.Errorf("неизвестное действие")
	})
	reg("conflicts", func(ctx context.Context, a Args) (any, error) { return M{"items": zapret.Conflicts()}, nil })
	reg("conflicts_fix", func(ctx context.Context, a Args) (any, error) {
		done, err := zapret.FixConflicts()
		return M{"done": done}, err
	})
	reg("strategy_list", func(ctx context.Context, a Args) (any, error) {
		switch a.S("kind") {
		case "v":
			if a.B("refresh") {
				return job(ctx, "v_download", "Загрузка стратегий v", func(j *app.Job) error { return zapret.DownloadV(j.Ctx(), j) })
			}
			var out []M
			for _, i := range zapret.VIds() {
				out = append(out, M{"id": fmt.Sprintf("v%d", i), "label": fmt.Sprintf("Стратегия v%d", i), "body": zapret.Join(zapret.StrategyV(i))})
			}
			return M{"items": out}, nil
		case "dv":
			if a.B("refresh") {
				return job(ctx, "dv_download", "Загрузка стратегий Discord", func(j *app.Job) error { return zapret.DownloadDv(j.Ctx(), j) })
			}
			return M{"items": zapret.DvList()}, nil
		case "flowseal":
			if a.B("peek") {
				return M{"items": zapret.FlowsealList()}, nil
			}
			if a.B("refresh") || len(zapret.FlowsealList()) == 0 {
				return job(ctx, "flowseal_download", "Загрузка стратегий Flowseal", zapret.DownloadFlowseal)
			}
			return M{"items": zapret.FlowsealList()}, nil
		case "flowseal2":
			if a.B("peek") {
				return M{"items": zapret.Flowseal2List()}, nil
			}
			if a.B("refresh") || len(zapret.Flowseal2List()) == 0 {
				return job(ctx, "flowseal2_download", "Загрузка стратегий Flowseal 2.0", zapret.DownloadFlowseal2)
			}
			return M{"items": zapret.Flowseal2List()}, nil
		case "youtube":
			if a.B("peek") {
				return M{"items": zapret.YoutubeList()}, nil
			}
			if a.B("refresh") || len(zapret.YoutubeList()) == 0 {
				return job(ctx, "youtube_download", "Загрузка стратегий YouTube", func(j *app.Job) error { return zapret.DownloadYoutube(j.Ctx(), j) })
			}
			return M{"items": zapret.YoutubeList()}, nil
		case "gvideo":
			if a.B("peek") {
				return M{"items": zapret.GVideoList()}, nil
			}
			if a.B("refresh") || len(zapret.GVideoList()) == 0 {
				return job(ctx, "gvideo_download", "Загрузка стратегий googlevideo", func(j *app.Job) error { return zapret.DownloadGVideo(j.Ctx(), j) })
			}
			return M{"items": zapret.GVideoList()}, nil
		}
		return nil, fmt.Errorf("неизвестный список")
	})
	reg("strategy_set", func(ctx context.Context, a Args) (any, error) {
		zapret.Mu.Lock()
		defer zapret.Mu.Unlock()
		var err error
		switch a.S("kind") {
		case "v":
			err = zapret.SetV(a.I("id"))
		case "flowseal":
			err = zapret.SetFlowseal(a.S("id"))
		case "flowseal2":
			if err := zapret.SetFlowseal2(a.S("id")); err != nil {
				return nil, err
			}
			return zapret.GetStatus2(), nil
		case "youtube":
			err = zapret.SetYoutube(a.S("id"))
		default:
			err = fmt.Errorf("неизвестный тип")
		}
		if err != nil {
			return nil, err
		}
		return zapret.GetStatus(), nil
	})
	reg("youtube_quic_set", func(ctx context.Context, a Args) (any, error) { return nil, zapret.SetYoutubeQuic(a.B("on")) })
	reg("discord_status", func(ctx context.Context, a Args) (any, error) { return zapret.DiscordStatus(), nil })
	reg("discord_set", func(ctx context.Context, a Args) (any, error) {
		zapret.Mu.Lock()
		defer zapret.Mu.Unlock()
		return zapret.DiscordStatus(), zapret.SetDiscord(a.S("num"))
	})
	reg("discord_fake", func(ctx context.Context, a Args) (any, error) { return nil, zapret.SetDiscordFake(a.S("file")) })
	reg("game_status", func(ctx context.Context, a Args) (any, error) { return zapret.GameStatus(), nil })
	reg("game_set", func(ctx context.Context, a Args) (any, error) {
		zapret.Mu.Lock()
		defer zapret.Mu.Unlock()
		return nil, zapret.SetGame(a.S("choice"))
	})
	reg("game_fake", func(ctx context.Context, a Args) (any, error) { return nil, zapret.SetGameFake(a.S("file")) })
	reg("game_xtreme", func(ctx context.Context, a Args) (any, error) { return nil, zapret.ToggleXtreme() })
	reg("opt_set", func(ctx context.Context, a Args) (any, error) {
		if err := zapret.SetOpt(a.S("what"), a.S("val"), ctx); err != nil {
			return nil, err
		}
		return zapret.GetStatus(), nil
	})
	reg("nfqws_opt_get", func(ctx context.Context, a Args) (any, error) {
		return M{"content": zapret.GetOpt(), "args": argsPreview()}, nil
	})
	reg("nfqws_opt_set", func(ctx context.Context, a Args) (any, error) { return nil, zapret.SetRaw(a.S("content")) })
	reg("nochange_set", func(ctx context.Context, a Args) (any, error) { return nil, zapret.ListNochange(a.S("id"), a.B("on")) })
	reg("export_router", func(ctx context.Context, a Args) (any, error) { return M{"text": zapret.ExportRouter()}, nil })
	reg("ports_get", func(ctx context.Context, a Args) (any, error) {
		return zapret.GetPorts(), nil
	})
	reg("ports_set", func(ctx context.Context, a Args) (any, error) {
		mode := a.S("mode")
		if mode == "" {
			mode = "manual" // panels before P4 sent bare lists — a hand-set list it stays
		}
		return zapret.SetPorts(mode, a.S("tcp"), a.S("udp"))
	})
	reg("lists_status", func(ctx context.Context, a Args) (any, error) {
		ls, err := zapret.ListsStatus()
		return M{"lists": ls}, err
	})
	reg("list_get", func(ctx context.Context, a Args) (any, error) {
		c, li, err := zapret.ListGet(a.S("id"))
		return M{"content": c, "info": li}, err
	})
	reg("list_set", func(ctx context.Context, a Args) (any, error) {
		li, err := zapret.ListSet(a.S("id"), a.S("content"))
		return M{"info": li}, err
	})
	reg("list_restore", func(ctx context.Context, a Args) (any, error) {
		li, err := zapret.ListRestore(ctx, a.S("id"))
		if err != nil {
			return nil, err
		}
		c, _, _ := zapret.ListGet(a.S("id"))
		return M{"content": c, "info": li}, nil
	})
	reg("excl_auto", func(ctx context.Context, a Args) (any, error) { return nil, zapret.SetExclAuto(a.S("v")) })
	reg("add_user_domains", func(ctx context.Context, a Args) (any, error) {
		ds, err := zapret.ParseDomains(a.S("domains"))
		if err != nil {
			return nil, err
		}
		if err := zapret.AddUserDomain(ds); err != nil {
			return nil, err
		}
		return nil, zapret.Restart()
	})

	// ---------- strategy test ----------
	reg("test_status", func(ctx context.Context, a Args) (any, error) { return TestStatus(), nil })
	reg("test_start", func(ctx context.Context, a Args) (any, error) {
		if app.S().DirectAll { // тест поднимает временный winws — при «Всё напрямую» нельзя (П11)
			return nil, app.ErrDirectAll
		}
		mode := a.S("mode")
		var doms []string
		if mode == "domain" {
			var err error
			if doms, err = zapret.ParseDomains(a.S("domains")); err != nil {
				return nil, err
			}
		}
		ok := false
		for _, m := range zapret.TestModes {
			if m == mode {
				ok = true
			}
		}
		if !ok {
			return nil, fmt.Errorf("неизвестный режим теста")
		}
		if mode != "current" && zapret.Guard() != nil {
			return nil, zapret.ErrNochange
		}
		if (mode == "custom" || mode == "custom_yt") && strings.TrimSpace(zapret.CustomTest()) == "" {
			return nil, fmt.Errorf("список своих стратегий пуст — добавьте их и сохраните")
		}
		extra := a.S("extra")
		if _, err := zapret.ParseTestExtra(mode, extra); err != nil {
			return nil, err
		}
		return job(ctx, "strategy_test", "Тест стратегий", func(j *app.Job) error {
			_, err := zapret.RunTestAll(j, mode, doms, extra)
			return err
		})
	})
	reg("test_apply", func(ctx context.Context, a Args) (any, error) {
		zapret.Mu.Lock()
		defer zapret.Mu.Unlock()
		extra, err := zapret.TestApply(a.S("key"), a.S("name"))
		if err != nil {
			return nil, err
		}
		return M{"ok": true, "extra": extra}, nil
	})
	reg("test_stop", func(ctx context.Context, a Args) (any, error) { return M{"ok": app.CancelJob("strategy_test")}, nil })
	reg("test_results", func(ctx context.Context, a Args) (any, error) { return zapret.LoadResults(a.S("mode")), nil })
	reg("test_clear", func(ctx context.Context, a Args) (any, error) { zapret.ClearResults(a.S("mode")); return nil, nil })
	reg("test_custom_set", func(ctx context.Context, a Args) (any, error) {
		n, err := zapret.SetCustomTest(a.S("content"))
		return M{"count": n}, err
	})
	reg("autobest_set", func(ctx context.Context, a Args) (any, error) {
		mode := a.S("mode")
		timesCSV := a.S("times")
		if timesCSV == "" {
			timesCSV = a.S("time")
		}
		times, err := zapret.ParseAutobestTimes(timesCSV)
		if err != nil {
			return nil, err
		}
		interval := a.I("interval_h")
		if interval < 0 || interval > 24 {
			return nil, fmt.Errorf("неверный интервал")
		}
		days, err := zapret.ParseAutobestDays(a.S("days"))
		if err != nil {
			return nil, err
		}
		_ = days
		t := ""
		if len(times) > 0 {
			t = times[0]
		}
		switch mode {
		case "v", "flowseal", "v_flowseal":
		default:
			mode = "v_flowseal"
		}
		if _, err := app.UpdateChecked(func(s *app.Settings) {
			s.AutobestTime, s.AutobestMode = t, mode
			s.AutobestTimes = strings.Join(times, ",")
			s.AutobestIntervalH = interval
			s.AutobestDays = a.S("days")
		}); err != nil {
			return nil, err
		}
		return TestStatus(), nil
	})
	reg("autobest_run", func(ctx context.Context, a Args) (any, error) {
		if app.S().DirectAll {
			return nil, app.ErrDirectAll
		}
		return job(ctx, "strategy_test", "Автоподбор стратегии", zapret.AutoBest)
	})
	reg("autobest_clear", func(ctx context.Context, a Args) (any, error) { zapret.AutoLastClear(); return nil, nil })

	// ---------- Zapret2 ----------
	reg("z2_status", func(ctx context.Context, a Args) (any, error) { return zapret.GetStatus2(), nil })
	reg("z2_action", func(ctx context.Context, a Args) (any, error) {
		switch a.S("action") {
		case "install", "update":
			return job(ctx, "install_zapret2", "Установка Zapret2", zapret.Install2)
		case "defender_allow":
			return job(ctx, "defender_allow_zapret2", "Исключение Защитника и установка Zapret2", zapret.DefenderAllowAndInstall2)
		case "remove":
			_ = app.AutoBackup("перед удалением Zapret2")
			return job(ctx, "remove_zapret2", "Удаление Zapret2", zapret.Remove2)
		case "start":
			return nil, zapret.SetEnabled2(true)
		case "stop":
			return nil, zapret.SetEnabled2(false)
		case "youtube_ws":
			return nil, zapret.SetYoutubeWS(a.S("mode"))
		}
		return nil, fmt.Errorf("неизвестное действие")
	})
	reg("z2_opt_get", func(ctx context.Context, a Args) (any, error) { return M{"content": zapret.Opt2Get()}, nil })
	reg("z2_opt_set", func(ctx context.Context, a Args) (any, error) { return nil, zapret.SetOpt2(a.S("content")) })
	reg("z2_ports_get", func(ctx context.Context, a Args) (any, error) { return zapret.Ports2Info(), nil })
	reg("z2_ports_set", func(ctx context.Context, a Args) (any, error) {
		return zapret.SetPorts2(a.S("mode"), a.S("tcp"), a.S("udp"))
	})
	reg("z2_list_get", func(ctx context.Context, a Args) (any, error) { return zapret.List2Get(), nil })
	reg("z2_list_set", func(ctx context.Context, a Args) (any, error) {
		var items []zapret.Z2ProfInfo
		if err := a.Into("items", &items); err != nil {
			return nil, err
		}
		return zapret.List2Get(), zapret.List2Set(items)
	})
	reg("z2_list_default", func(ctx context.Context, a Args) (any, error) { return nil, zapret.List2Default() })
	reg("z2_config_rollback", func(ctx context.Context, a Args) (any, error) { return nil, zapret.Config2Rollback() })
	reg("z2_blob_get", func(ctx context.Context, a Args) (any, error) { return zapret.Blobs2Get(), nil })
	reg("z2_blob_set", func(ctx context.Context, a Args) (any, error) {
		var items []struct {
			Name string `json:"name"`
			On   bool   `json:"on"`
		}
		if err := a.Into("items", &items); err != nil {
			return nil, err
		}
		on := make(map[string]bool, len(items))
		for _, it := range items {
			on[it.Name] = it.On
		}
		return zapret.Blobs2Get(), zapret.Blobs2Set(on)
	})
	reg("z2_blob_check", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "z2_blobs", "Проверка блобов Zapret2", zapret.CheckBlobs2)
	})

	// ---------- hosts ----------
	reg("hosts_status", func(ctx context.Context, a Args) (any, error) { return hosts.Status(), nil })
	reg("hosts_toggle", func(ctx context.Context, a Args) (any, error) {
		on, err := hosts.Toggle(a.S("id"))
		return M{"enabled": on}, err
	})
	reg("hosts_geohide", func(ctx context.Context, a Args) (any, error) { return nil, hosts.ReplaceGeoHide(ctx, a.S("region")) })
	reg("hosts_auto", func(ctx context.Context, a Args) (any, error) { return hosts.SetAuto(a.S("mode") == "on") })
	reg("hosts_reset", func(ctx context.Context, a Args) (any, error) { return nil, hosts.Reset() })
	reg("hosts_file_get", func(ctx context.Context, a Args) (any, error) {
		t, err := hosts.FileGet()
		return M{"content": t}, err
	})
	reg("hosts_file_set", func(ctx context.Context, a Args) (any, error) { return nil, hosts.FileSet(a.S("content")) })

	// ---------- DoH ----------
	reg("doh_status", func(ctx context.Context, a Args) (any, error) {
		st := doh.Status(a.B("adapters"))
		st.HostsExtra = hosts.HasExtra()
		// Foreign VPNs (1.3.6, B5): the network page warns that Force
		// DNS can break a foreign client's own resolution.
		snap := routing.LoadForeignSnapshot()
		b, err := json.Marshal(st)
		if err != nil {
			return st, nil
		}
		var m map[string]any
		if json.Unmarshal(b, &m) != nil {
			return st, nil
		}
		m["foreign_names"] = snap.Names
		m["foreign_tun"] = snap.ForeignTUN
		return m, nil
	})
	reg("doh_enable", func(ctx context.Context, a Args) (any, error) { return nil, doh.Enable(a.B("on")) })
	reg("doh_set", func(ctx context.Context, a Args) (any, error) {
		return nil, doh.SetProvider(a.S("provider"), a.S("custom"))
	})
	reg("doh_mode", func(ctx context.Context, a Args) (any, error) { return nil, doh.SetMode(a.S("mode")) })
	reg("doh_force", func(ctx context.Context, a Args) (any, error) { return nil, doh.SetForce(a.B("on")) })
	reg("doh_bootstrap", func(ctx context.Context, a Args) (any, error) { return nil, doh.SetBootstrap(a.S("value")) })
	reg("doh_failover_set", func(ctx context.Context, a Args) (any, error) {
		var chain []string
		if s := a.S("chain"); s != "" {
			chain = strings.Split(s, ",")
		}
		if err := doh.SetFailover(a.B("fo"), a.B("direct"), chain); err != nil {
			return nil, err
		}
		return doh.Status(false).Failover, nil
	})
	reg("doh_own_set", func(ctx context.Context, a Args) (any, error) {
		if err := doh.OwnSet(a.S("action"), a.S("url"), a.S("name")); err != nil {
			return nil, err
		}
		return doh.Status(false).Own, nil
	})
	reg("doh_boot_check", func(ctx context.Context, a Args) (any, error) { return doh.BootCheck(true), nil })
	reg("doh_test", func(ctx context.Context, a Args) (any, error) {
		ips, d, err := doh.Test(ctx, a.S("provider"), a.S("name"))
		if err != nil {
			return nil, err
		}
		return M{"ips": ips, "ms": d.Milliseconds()}, nil
	})

	// ---------- system ----------
	reg("astra_desktop_status", func(ctx context.Context, a Args) (any, error) {
		return routing.DesktopStatus(ctx), nil
	})
	reg("astra_desktop_set", func(ctx context.Context, a Args) (any, error) {
		scope, ok := a["scope"].(string)
		apps, okApps := a["apps"].(string)
		tcp, okTCP := a["tcp_only"].(bool)
		udp, udpOK := a["udp"].(bool)
		solo, soloOK := a["solo"].(bool)
		quic, quicOK := a["quic_vpn"].(bool)
		_, hasQUIC := a["quic_vpn"]
		if len(a) == 4 {
			_, u := a["udp"]
			_, s := a["solo"]
			udpOK = !u
			soloOK = !s
		}
		if (hasQUIC && (!quicOK || len(a) != 7)) || (!hasQUIC && len(a) != 4 && len(a) != 6) || !udpOK || !soloOK || a["confirm"] != true || !ok || !okApps || !okTCP || len(apps) > 8192 || (scope != "all" && scope != "apps" && scope != "off") {
			return nil, fmt.Errorf("подтвердите параметры ASTRA")
		}
		if scope == "off" {
			scope = ""
		}
		cfg := routing.AstraSettings{Scope: scope, TCPOnly: tcp, UDP: udp, Solo: solo, QUICVPN: quic}
		if quic && (!solo || !udp || tcp) || solo && scope != "all" || scope == "" && (udp || tcp || apps != "") {
			return nil, fmt.Errorf("несовместимые параметры ASTRA")
		}
		if apps != "" {
			cfg.Apps = strings.Split(apps, "\n")
		}
		return job(ctx, "routing", "ASTRA для Windows", func(j *app.Job) error { return routing.SetDesktop(j.Ctx(), cfg, j.Say) })
	})
	reg("astra_check", func(ctx context.Context, a Args) (any, error) {
		if len(a) != 0 {
			return nil, fmt.Errorf("проверка ASTRA не принимает параметры")
		}
		return job(ctx, "astra_check", "Проверка ASTRA", checkASTRA)
	})
	reg("system_status", func(ctx context.Context, a Args) (any, error) {
		return struct {
			sysinfo.Status
			ASTRARevision string `json:"astra_revision"`
		}{sysinfo.GetStatus(), astra.Revision}, nil
	})
	reg("connectivity", func(ctx context.Context, a Args) (any, error) { return sysinfo.Connectivity(), nil })
	reg("quic_toggle", func(ctx context.Context, a Args) (any, error) {
		on, err := sysinfo.ToggleQuic()
		return M{"quic_blocked": on}, err
	})
	reg("ipv6_toggle", func(ctx context.Context, a Args) (any, error) {
		on, err := sysinfo.ToggleIPv6()
		return M{"ipv6_enabled": on}, err
	})
	reg("expert_toggle", func(ctx context.Context, a Args) (any, error) {
		on, err := zapret.ToggleExpert()
		return M{"expert_mode": on}, err
	})
	reg("mirror_set", func(ctx context.Context, a Args) (any, error) { return nil, sysinfo.SetMirror(a.S("id")) })
	reg("time_sync", func(ctx context.Context, a Args) (any, error) {
		out, err := sysinfo.SyncTime()
		return M{"output": out}, err
	})
	reg("versions", func(ctx context.Context, a Args) (any, error) { return Versions(a.B("refresh")), nil })
	// data labels for the System page (П12): strategy lists + the blob registry
	reg("lists_info", func(ctx context.Context, a Args) (any, error) {
		b := zapret.Blobs2Get()
		have := 0
		for _, it := range b.Items {
			if it.Have {
				have++
			}
		}
		return M{"lists": zapret.ListsInfo(), "blobs": M{"total": b.Total, "enabled": b.Enabled, "have": have}}, nil
	})

	// ---------- платформа (П11): события, «Всё напрямую», бэкап, расписания, «Что нового» ----------
	reg("events", func(ctx context.Context, a Args) (any, error) {
		n := a.I("n")
		if n <= 0 {
			n = 15
		}
		return M{"items": app.Events(n)}, nil
	})
	reg("direct_set", func(ctx context.Context, a Args) (any, error) {
		on := a.B("on")
		return job(ctx, "direct_all", "Режим «Всё напрямую»", func(j *app.Job) error { return DirectSet(j, on) })
	})
	reg("backup_list", func(ctx context.Context, a Args) (any, error) { return M{"items": app.ListBackups()}, nil })
	reg("backup_create", func(ctx context.Context, a Args) (any, error) {
		if a.S("scope") == "simple-rules" {
			if err := app.AutoBackup("перед изменением маршрутов"); err != nil {
				return nil, err
			}
			return M{"ok": true}, nil
		}
		info, err := app.CreateBackup(a.S("name"), false, "")
		if err != nil {
			return nil, err
		}
		return info, nil
	})
	reg("backup_delete", func(ctx context.Context, a Args) (any, error) { return nil, app.DeleteBackup(a.S("name")) })
	reg("backup_export", func(ctx context.Context, a Args) (any, error) {
		data, err := app.ExportBackup(a.S("name"))
		if err != nil {
			return nil, err
		}
		return M{"filename": a.S("name"), "b64": base64.StdEncoding.EncodeToString(data)}, nil
	})
	reg("backup_preview", func(ctx context.Context, a Args) (any, error) {
		return BackupPreview(a.S("name"), a.S("data"))
	})
	reg("backup_restore", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		var bk *app.Backup
		var err error
		if id := a.S("id"); id != "" {
			bk, err = pendingBackup(id)
			if err == nil {
				defer dropPending(id)
			}
		} else {
			bk, err = app.ReadStoredBackup(a.S("name"))
		}
		if err != nil {
			return nil, err
		}
		return job(ctx, "backup_restore", "Восстановление настроек", func(j *app.Job) error {
			appearanceWorkerBarrier("backup_restore")
			return markAppearanceJobConflict(j, RestoreBackupExpected(j, bk, expected))
		})
	})
	reg("upd_get", func(ctx context.Context, a Args) (any, error) {
		s := app.S()
		st := loadUpdState()
		return M{"check_h": s.UpdCheckH, "night": s.NightUpd, "time": s.NightUpdTime,
			"last_check": st.LastCheck, "last_night": st.LastNight, "log": UpdLog(30)}, nil
	})
	reg("upd_set", func(ctx context.Context, a Args) (any, error) {
		h := a.I("check_h")
		switch h {
		case 0, 6, 12, 24:
		default:
			return nil, fmt.Errorf("интервал проверки версий: 0 (только вручную), 6, 12 или 24 часа")
		}
		t := a.S("time")
		if t == "" {
			t = "04:40"
		}
		var hh, mm int
		if n, _ := fmt.Sscanf(t, "%d:%d", &hh, &mm); n != 2 || hh > 23 || mm > 59 {
			return nil, fmt.Errorf("неверное время ночного обновления")
		}
		t = fmt.Sprintf("%02d:%02d", hh, mm)
		night := a.B("night")
		if _, err := app.UpdateChecked(func(s *app.Settings) { s.UpdCheckH, s.NightUpd, s.NightUpdTime = h, night, t }); err != nil {
			return nil, err
		}
		return M{"check_h": h, "night": night, "time": t}, nil
	})
	reg("upd_log", func(ctx context.Context, a Args) (any, error) { return M{"lines": UpdLog(60)}, nil })
	reg("whatsnew", func(ctx context.Context, a Args) (any, error) { return WhatsNew(), nil })
	reg("whatsnew_ack", func(ctx context.Context, a Args) (any, error) { WhatsNewAck(); return nil, nil })
	reg("self_check", func(ctx context.Context, a Args) (any, error) { return SelfCheck(a.B("force")), nil })
	reg("self_update", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "self_update", "Обновление Zapret Manager", SelfUpdate)
	})
	reg("uninstall_all", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "uninstall_all", "Удаление Zapret Manager", UninstallAll)
	})

	// ---------- TG WS Proxy ----------
	reg("tg_status", func(ctx context.Context, a Args) (any, error) {
		return M{"items": tg.Status(), "lan_ip": sysinfo.LanIP()}, nil
	})
	reg("tg_install", func(ctx context.Context, a Args) (any, error) {
		id := a.S("id")
		return job(ctx, "tg_install_"+id, "Установка TG WS Proxy", func(j *app.Job) error { return tg.Install(j, id) })
	})
	reg("tg_remove", func(ctx context.Context, a Args) (any, error) {
		id := a.S("id")
		return job(ctx, "tg_remove_"+id, "Удаление TG WS Proxy", func(j *app.Job) error { return tg.Remove(j, id) })
	})
	reg("tg_action", func(ctx context.Context, a Args) (any, error) { return nil, tg.Action(a.S("id"), a.S("action")) })
	reg("tg_config", func(ctx context.Context, a Args) (any, error) {
		var c tg.Config
		if err := a.Into("config", &c); err != nil {
			return nil, err
		}
		return nil, tg.Configure(a.S("id"), c)
	})
	reg("tg_restart_all", func(ctx context.Context, a Args) (any, error) { tg.RestartAll(); return nil, nil })
	reg("tg_ext_check", func(ctx context.Context, a Args) (any, error) {
		return tg.CheckExt(ctx, a.S("id"), a.S("host"))
	})

	// ---------- AmneziaWG ----------
	reg("awg_status", func(ctx context.Context, a Args) (any, error) { return awg.Status(), nil })
	reg("awg_client", func(ctx context.Context, a Args) (any, error) {
		if a.S("action") == "remove" {
			return awgMutation(ctx, "Удаление AmneziaWG", awg.RemoveClient)
		}
		return awgMutation(ctx, "Установка AmneziaWG", awg.InstallClient)
	})
	reg("awg_conf_get", func(ctx context.Context, a Args) (any, error) {
		c, err := awg.GetConf(a.S("name"))
		return M{"content": c}, err
	})
	reg("awg_conf_set", func(ctx context.Context, a Args) (any, error) {
		name, content := a.S("name"), a.S("content")
		return awgMutation(ctx, "Сохранение туннеля AmneziaWG", func(j *app.Job) error {
			return awg.SaveConf(name, content)
		})
	})
	reg("awg_tunnel", func(ctx context.Context, a Args) (any, error) {
		n, action := a.S("name"), a.S("action")
		var label string
		var run func(*app.Job) error
		switch action {
		case "start", "stop":
			label = "Остановка туннеля AmneziaWG"
			if action == "start" {
				label = "Запуск туннеля AmneziaWG"
			}
			run = func(j *app.Job) error { return awg.SetRunning(j.Ctx(), n, action == "start") }
		case "delete":
			label = "Удаление туннеля AmneziaWG"
			run = func(j *app.Job) error { return awg.Delete(n) }
		case "full_on", "full_off":
			label = "Изменение маршрута AmneziaWG"
			run = func(j *app.Job) error { return awg.SetFullRoute(n, action == "full_on") }
		default:
			return nil, fmt.Errorf("неизвестное действие")
		}
		return awgMutation(ctx, label, run)
	})
	reg("warp_generate", func(ctx context.Context, a Args) (any, error) {
		var o awg.WarpOpts
		_ = a.Into("opts", &o)
		return awgMutation(ctx, "Генерация WARP", func(j *app.Job) error { return awg.GenerateWarp(j, o) })
	})
	reg("awg_fix_set", func(ctx context.Context, a Args) (any, error) {
		if err := awg.FixSetMode(a.S("mode")); err != nil {
			return nil, err
		}
		return awg.FixStatus(), nil
	})
	reg("awg_fix_skip", func(ctx context.Context, a Args) (any, error) {
		if err := awg.FixSetSkip(a.S("name"), a.B("off")); err != nil {
			return nil, err
		}
		return awg.FixStatus(), nil
	})
	reg("awg_fix_reset", func(ctx context.Context, a Args) (any, error) {
		awg.FixReset()
		return awg.FixStatus(), nil
	})

	// ---------- ByeTube ----------
	reg("bt_status", func(ctx context.Context, a Args) (any, error) { return byetube.Status(), nil })
	reg("bt_action", func(ctx context.Context, a Args) (any, error) {
		switch a.S("action") {
		case "install", "update":
			return job(ctx, "bytetube_install", "Установка ByeTube", byetube.Install)
		case "remove":
			return job(ctx, "bytetube_remove", "Удаление ByeTube", byetube.Remove)
		case "start":
			return nil, byetube.SetEnabled(true)
		case "stop":
			return nil, byetube.SetEnabled(false)
		}
		return nil, fmt.Errorf("неизвестное действие")
	})
	reg("bt_config", func(ctx context.Context, a Args) (any, error) {
		var c byetube.Config
		if err := a.Into("config", &c); err != nil {
			return nil, err
		}
		return nil, byetube.Configure(c)
	})
	reg("bt_test", func(ctx context.Context, a Args) (any, error) {
		if app.S().DirectAll {
			return nil, app.ErrDirectAll
		}
		extra := zapret.Lines(a.S("extra"))
		return job(ctx, "bytetube_test", "Тест стратегий ByeDPI", func(j *app.Job) error { return byetube.RunTest(j, extra) })
	})
	reg("bt_results", func(ctx context.Context, a Args) (any, error) { return M{"rows": byetube.Results()}, nil })
	reg("bt_auto", func(ctx context.Context, a Args) (any, error) { return nil, byetube.SetAuto(a.B("on")) })

	// ---------- routing: Steer / Forkozz / Mixomo ----------
	reg("rt_status", func(ctx context.Context, a Args) (any, error) { return routing.Status(), nil })
	reg("rt_action", func(ctx context.Context, a Args) (any, error) {
		switch a.S("action") {
		case "install", "update":
			return job(ctx, "routing", "Установка Mihomo", routing.Install)
		case "ui":
			return job(ctx, "routing", "Установка веб-интерфейса", routing.InstallUI)
		case "remove":
			return job(ctx, "routing", "Удаление Mihomo", routing.Remove)
		case "lists":
			return job(ctx, "routing", "Обновление списков", func(j *app.Job) error {
				if err := routing.UpdateLists(j.Ctx(), j.Say, true); err != nil {
					j.Say("!! %v", err)
				}
				return routing.Restart()
			})
		case "start", "restart":
			return nil, routing.SetEngine(true)
		case "stop":
			return nil, routing.SetEngine(false)
		case "refresh_subs":
			return nil, routing.RefreshProviders()
		}
		return nil, fmt.Errorf("неизвестное действие")
	})
	reg("rt_section_save", func(ctx context.Context, a Args) (any, error) {
		var s routing.Section
		if err := a.Into("section", &s); err != nil {
			return nil, err
		}
		return job(ctx, "routing", "Применение секции", func(j *app.Job) error {
			_, err := routing.SaveSection(j.Ctx(), s)
			if err == nil {
				j.Say("==> Секция «%s» сохранена и применена", s.Name)
			}
			return err
		})
	})
	reg("rt_section_delete", func(ctx context.Context, a Args) (any, error) { return nil, routing.DeleteSection(ctx, a.S("id")) })
	reg("rt_section_move", func(ctx context.Context, a Args) (any, error) {
		return nil, routing.MoveSection(ctx, a.S("id"), a.I("dir"))
	})
	reg("rt_globals", func(ctx context.Context, a Args) (any, error) {
		var g routing.Globals
		if err := a.Into("globals", &g); err != nil {
			return nil, err
		}
		return nil, routing.SetGlobals(ctx, g)
	})
	reg("rt_catalogs", func(ctx context.Context, a Args) (any, error) { return routing.CatalogsInfoGet(), nil })
	reg("rt_catalog_set", func(ctx context.Context, a Args) (any, error) {
		var cats []routing.Catalog
		if err := a.Into("catalogs", &cats); err != nil {
			return nil, err
		}
		return job(ctx, "routing", "Каталоги списков", func(j *app.Job) error {
			return routing.SetCatalogs(j.Ctx(), cats, j.Say)
		})
	})
	reg("rt_lists_rebuild", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "routing", "Пересборка списков", func(j *app.Job) error {
			return routing.RebuildLists(j.Ctx(), j.Say)
		})
	})
	reg("rt_checkall", func(ctx context.Context, a Args) (any, error) { return routing.CheckAll(), nil })
	reg("rt_subinfo", func(ctx context.Context, a Args) (any, error) {
		infos, err := routing.SubInfos()
		if err != nil {
			return M{"error": err.Error()}, nil
		}
		return M{"infos": infos}, nil
	})
	reg("rt_steer", func(ctx context.Context, a Args) (any, error) {
		var s routing.Steer
		if err := a.Into("steer", &s); err != nil {
			return nil, err
		}
		return job(ctx, "routing", "Steer", func(j *app.Job) error {
			if err := routing.SaveSteer(j.Ctx(), s, j.Say); err != nil {
				return err
			}
			j.Say("==> Готово")
			return nil
		})
	})
	reg("rt_warp_recreate", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "routing", "Новые ключи WARP", func(j *app.Job) error { return routing.RecreateWarp(j.Ctx(), j.Say) })
	})
	reg("rt_mixomo_get", func(ctx context.Context, a Args) (any, error) { return M{"content": routing.MixomoGet()}, nil })
	reg("rt_mixomo_set", func(ctx context.Context, a Args) (any, error) { return nil, routing.MixomoSet(a.S("content")) })
	reg("rt_mixomo_generate", func(ctx context.Context, a Args) (any, error) {
		var m routing.Mixomo
		if err := a.Into("mixomo", &m); err != nil {
			return nil, err
		}
		return job(ctx, "routing", "Mixomo: конфигурация по подписке", func(j *app.Job) error {
			if err := routing.MixomoGenerate(j.Ctx(), m, j.Say); err != nil {
				return err
			}
			j.Say("==> Готово, Mixomo запущен")
			return nil
		})
	})
	reg("rt_mixomo_settings", func(ctx context.Context, a Args) (any, error) {
		var m routing.Mixomo
		if err := a.Into("mixomo", &m); err != nil {
			return nil, err
		}
		return nil, routing.MixomoSettings(ctx, m)
	})
	reg("rt_groups", func(ctx context.Context, a Args) (any, error) {
		g, err := routing.Groups()
		return M{"groups": g}, err
	})
	reg("rt_select", func(ctx context.Context, a Args) (any, error) {
		return nil, routing.SelectContext(ctx, a.S("group"), a.S("node"))
	})
	reg("rt_delay", func(ctx context.Context, a Args) (any, error) {
		d, err := routing.TestDelayContext(ctx, a.S("group"))
		return M{"delays": d}, err
	})
	reg("rt_explain", func(ctx context.Context, a Args) (any, error) {
		return routing.ExplainRouteProg(a.S("target"), a.S("program")), nil
	})

	reg("rt_explain_preview", func(ctx context.Context, a Args) (any, error) {
		proposed := Args{}
		if draft, ok := a["draft"]; ok {
			proposed["expected"] = draft
		}
		expected, err := vpnRuleExpectation(proposed)
		if err != nil {
			return nil, err
		}
		current, preview, err := routing.ExplainRoutePreview(a.S("target"), a.S("program"), expected)
		if err != nil {
			return nil, err
		}
		out := M{"current": current}
		if preview != nil {
			out["preview"] = preview
		}
		return out, nil
	})

	// ---- VPN page (1.3.0): subscriptions, nodes, plain-words routing ----
	reg("vpn_status", func(ctx context.Context, a Args) (any, error) { return routing.VPNStatus(), nil })
	reg("vpn_source", func(ctx context.Context, a Args) (any, error) {
		src, err := routing.VPNSource(a.S("id"))
		return M{"content": src}, err
	})
	reg("vpn_add", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "routing", "Добавление подписки VPN", func(j *app.Job) error {
			_, err := routing.VPNAdd(j.Ctx(), a.S("content"), j.Say)
			return err
		})
	})
	reg("vpn_update", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "routing", "Обновление подписки VPN", func(j *app.Job) error {
			return routing.VPNUpdate(j.Ctx(), a.S("id"), j.Say)
		})
	})
	reg("vpn_edit", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "routing", "Изменение подписки VPN", func(j *app.Job) error {
			return routing.VPNEdit(j.Ctx(), a.S("id"), a.S("name"), a.S("url"), a.S("content"), j.Say)
		})
	})
	reg("vpn_delete", func(ctx context.Context, a Args) (any, error) {
		return nil, routing.VPNDelete(ctx, a.S("id"))
	})
	reg("vpn_sub_toggle", func(ctx context.Context, a Args) (any, error) {
		return nil, routing.VPNSubToggle(ctx, a.S("id"), a.B("on"))
	})
	reg("vpn_enable", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "routing", "Переключение VPN", func(j *app.Job) error {
			return routing.VPNEnable(j.Ctx(), a.B("on"), j.Say)
		})
	})
	reg("vpn_select", func(ctx context.Context, a Args) (any, error) {
		return nil, routing.VPNSelectContext(ctx, a.S("cfg"))
	})
	reg("architecture_source", func(ctx context.Context, a Args) (any, error) {
		return architectureSource(a.S("id"))
	})
	reg("vpn_ping_start", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "vpn_ping_live", "Проверка серверов VPN", func(j *app.Job) error {
			return routing.VPNPingLiveContext(j.Ctx())
		})
	})
	reg("vpn_ping", func(ctx context.Context, a Args) (any, error) {
		d, err := routing.VPNPingContext(ctx)
		return M{"delays": d}, err
	})
	reg("vpn_buckets", func(ctx context.Context, a Args) (any, error) {
		b, off, err := decodeVPNBuckets(a)
		if err != nil {
			return nil, err
		}
		expected, err := vpnRuleExpectation(a)
		if err != nil {
			return nil, err
		}
		if raw, present := a["group_edit"]; present {
			if err := exactGroupRuleShape(a); err != nil {
				return nil, err
			}
			kind, receipt, err := decodeGroupRuleEdit(raw)
			if err != nil {
				return nil, err
			}
			if err := routing.ValidateGroupRuleEdit(kind, receipt, b, off, expected); err != nil {
				return nil, err
			}
			id, err := app.StartGroupedJobContext(ctx, "routing", "Групповая операция маршрутов", func(j *app.Job) error {
				return routing.VPNGroupRuleEdit(j.Ctx(), kind, receipt, j.Name, b, off, expected)
			})
			if err != nil {
				return nil, fmt.Errorf("маршрутизация уже выполняется — дождитесь окончания")
			}
			return M{"job": id}, nil
		}
		return job(ctx, "routing", "Маршрутизация VPN", func(j *app.Job) error {
			return routing.VPNSetBucketsChecked(j.Ctx(), b, off, expected)
		})
	})
	reg("vpn_auto", func(ctx context.Context, a Args) (any, error) {
		return nil, routing.VPNSetAuto(a.S("value"))
	})
	reg("vpn_auto_exclude", func(ctx context.Context, a Args) (any, error) {
		var codes []string
		if err := a.Into("codes", &codes); err != nil {
			return nil, fmt.Errorf("неверный список стран: %w", err)
		}
		return job(ctx, "routing", "Исключения автовыбора VPN", func(j *app.Job) error {
			return routing.VPNSetAutoExclude(j.Ctx(), codes)
		})
	})
	// Traffic mode (1.3.9): one three-way switch for the default
	// route. The routing half persists the mode and restarts mihomo;
	// the Zapret half lives here because web owns both packages.
	reg("vpn_traffic_mode", func(ctx context.Context, a Args) (any, error) {
		return job(ctx, "routing", "Режим трафика", func(j *app.Job) error {
			mode := a.S("mode")
			if err := routing.CheckTrafficMode(mode); err != nil {
				return err
			}
			// Order matters (1.3.18): the routing half goes first —
			// it persists the mode, rewrites the scope/exclude files
			// and the mihomo config, and restarts a flagged-on Zapret
			// engine onto the fresh files itself. Only then may the
			// Zapret half start or stop an engine: starting one before
			// the files were rewritten ran winws on the previous
			// mode's scope.
			if err := routing.SetTrafficMode(mode); err != nil {
				return err
			}
			return zapretForTrafficMode(mode)
		})
	})
	// App picker (1.3.6, part A): running + installed programs for the
	// bucket editor; the pick itself writes through vpn_buckets.
	reg("vpn_apps", func(ctx context.Context, a Args) (any, error) { return routing.AppsList(), nil })
	// The foreign-VPN peace opt-out (1.3.6, B): one checkbox.
	reg("vpn_foreign_off", func(ctx context.Context, a Args) (any, error) {
		return nil, routing.SetForeignOff(a.B("off"))
	})
}

func exactGroupRuleShape(a Args) error {
	for _, name := range []string{"buckets", "off"} {
		value, ok := a[name].(map[string]any)
		if !ok || len(value) != 3 {
			return fmt.Errorf("неполный точный список групповой операции")
		}
		for _, lane := range []string{"vpn", "direct", "zapret"} {
			if _, ok := value[lane].(string); !ok {
				return fmt.Errorf("неполный точный список групповой операции")
			}
		}
	}
	return nil
}

// A distinct, validated marker opts into the restricted group transaction.
// The normal save path never interprets or broadens its meaning.
func decodeGroupRuleEdit(raw any) (kind, receipt string, err error) {
	m, ok := raw.(map[string]any)
	if !ok || len(m) != 2 {
		return "", "", fmt.Errorf("неверная групповая операция")
	}
	kind, ok = m["kind"].(string)
	if !ok || (kind != routing.GroupRulesDelete && kind != routing.GroupRulesRestore) {
		return "", "", fmt.Errorf("неизвестная групповая операция")
	}
	receipt, ok = m["receipt"].(string)
	if !ok || (kind == routing.GroupRulesDelete && receipt != "") || (kind == routing.GroupRulesRestore && receipt == "") {
		return "", "", fmt.Errorf("неверный идентификатор восстановления")
	}
	return kind, receipt, nil
}

// Decode both lists before starting a job: malformed data must never
// be interpreted as an empty off-list (which would enable rules).
func decodeVPNBucketShape(a Args) (b, off routing.VPNBuckets, err error) {
	for _, field := range []struct {
		key string
		dst *routing.VPNBuckets
	}{{"buckets", &b}, {"off", &off}} {
		value, present := a[field.key]
		if !present && field.key == "off" {
			continue // legacy callers omit off to mean all rules enabled
		}
		obj, ok := value.(map[string]any)
		if !ok {
			return b, off, fmt.Errorf("неверный список маршрутов %s: ожидается объект", field.key)
		}
		for key, v := range obj {
			// encoding/json matches struct field names case-insensitively.
			switch strings.ToLower(key) {
			case "vpn", "direct", "zapret":
				if _, ok := v.(string); !ok {
					return b, off, fmt.Errorf("неверный список маршрутов %s.%s: ожидается строка", field.key, key)
				}
			}
		}
		if err := a.Into(field.key, field.dst); err != nil {
			return b, off, fmt.Errorf("неверный список маршрутов %s: %w", field.key, err)
		}
	}
	return b, off, nil
}

// Decode new rules, not a read-only compare-and-swap snapshot.
func decodeVPNBuckets(a Args) (b, off routing.VPNBuckets, err error) {
	b, off, err = decodeVPNBucketShape(a)
	if err != nil {
		return b, off, err
	}
	if err := routing.ValidateProcessBuckets(b); err != nil {
		return b, off, err
	}
	if err := routing.ValidateProcessBuckets(off); err != nil {
		return b, off, err
	}
	return b, off, nil
}

func vpnRuleExpectation(a Args) (*routing.VPNRuleExpectation, error) {
	raw, exists := a["expected"]
	if !exists {
		return nil, nil
	}
	m, ok := raw.(map[string]any)
	if !ok || len(m) != 2 {
		return nil, fmt.Errorf("неверный снимок предыдущих правил")
	}
	for _, key := range []string{"buckets", "off"} {
		rules, ok := m[key].(map[string]any)
		if !ok || len(rules) != 3 {
			return nil, fmt.Errorf("неполный снимок предыдущих правил")
		}
		for _, lane := range []string{"vpn", "direct", "zapret"} {
			if _, ok := rules[lane].(string); !ok {
				return nil, fmt.Errorf("неполный снимок предыдущих правил")
			}
		}
	}
	b, off, err := decodeVPNBucketShape(Args(m))
	if err != nil {
		return nil, err
	}
	return &routing.VPNRuleExpectation{Buckets: b, Off: off}, nil
}

// zapretForTrafficMode changes the default path without disabling an
// explicitly enabled Zapret engine. Routing has already refreshed its
// scope and reapplied the engine; an empty scope stops the process but
// keeps the user's enabled preference for the next bucket edit.
func zapretForTrafficMode(mode string) error {
	s := app.S()
	return applyTrafficModeZapret(mode, s.ZapretEnabled || s.Zapret2Enabled,
		zapret.Installed2, zapret.SetEnabled, zapret.SetEnabled2)
}

func applyTrafficModeZapret(mode string, enabled bool, installed2 func() bool, set1, set2 func(bool) error) error {
	if mode != routing.TrafficModeZapret || enabled {
		return nil
	}
	if installed2() {
		return set2(true)
	}
	return set1(true)
}

func argsPreview() string {
	a, err := zapret.BuildArgs()
	if err != nil {
		return "(" + err.Error() + ")"
	}
	return "winws.exe " + strings.Join(a, " ")
}

// ---------- aggregate status for the dashboard ----------

type DashInfo struct {
	Sys                sysinfo.Info       `json:"sys"`
	Zapret             zapret.Status      `json:"zapret"`
	Zapret2            zapret.Status2     `json:"zapret2"`
	DoH                doh.StatusInfo     `json:"doh"`
	Hosts              int                `json:"hosts_blocks"`
	TG                 []tg.ItemStatus    `json:"tg"`
	AWG                []awg.Tunnel       `json:"awg"`
	Bt                 byetube.StatusInfo `json:"bytetube"`
	Routing            routing.StatusInfo `json:"routing"`
	Internet           bool               `json:"internet"`
	Jobs               []app.JobStatus    `json:"jobs"`
	Theme              string             `json:"theme"`
	ThemePalette       app.ThemePalette   `json:"theme_palette"`
	AppearanceRevision string             `json:"appearance_revision"`
	MediaVersion       string             `json:"media_version"`
	Quic               bool               `json:"quic_blocked"`
	Direct             bool               `json:"direct"` // «Всё напрямую» (П11)
	Host               string             `json:"host"`   // 1.3.5: "console" | "service" | "" — who hosts this process
	AppIcon            string             `json:"app_icon"`
	UIMode             string             `json:"ui_mode"`
	OnboardingPending  bool               `json:"onboarding_pending"`
}

var (
	inetMu sync.Mutex
	inetOK bool
	inetAt time.Time
)

// HostKind names the host of this process for display: "console" when
// the console window hosts (1.3.5), "service" under the SCM, "" for a
// foreground/debug run.
func HostKind() string {
	if app.ConsoleMode {
		return "console"
	}
	if app.ServiceMode {
		return "service"
	}
	return ""
}

func Dashboard() DashInfo {
	inetMu.Lock()
	if time.Since(inetAt) > 30*time.Second {
		inetAt = time.Now()
		go func() {
			ok := sysinfo.InternetOK()
			inetMu.Lock()
			inetOK = ok
			inetMu.Unlock()
		}()
	}
	ok := inetOK
	inetMu.Unlock()
	d := DashInfo{Sys: sysinfo.Get(), Zapret: zapret.GetStatus(), Zapret2: zapret.GetStatus2(), DoH: doh.Status(false),
		TG: tg.Status(), AWG: awg.StatusTunnels(), Bt: byetube.Status(), Routing: routing.Status(), Internet: ok,
		Jobs: app.RunningJobs(), Quic: sysinfo.GetStatus().QuicBlocked, Direct: app.S().DirectAll,
		Host: HostKind()}
	// A palette and its revision are a single versioned snapshot. Never
	// attach a new revision to colors read before a concurrent commit.
	app.AppearanceMu.Lock()
	appearance, appearanceErr := currentAppearanceLocked()
	app.AppearanceMu.Unlock()
	if appearanceErr == nil {
		d.Theme, d.ThemePalette = appearance.Theme, appearance.Palette
		d.AppearanceRevision = fmt.Sprint(appearance.Revision)
		d.MediaVersion = appearance.MediaVersion
	}
	s := app.S()
	if appearanceErr != nil {
		// The panel may still display the current settings, but an empty
		// revision prevents a draft from being saved as if it were current.
		d.Theme, d.ThemePalette = s.Theme, s.ThemePalette
	}
	d.UIMode, d.OnboardingPending = s.UIMode, s.OnboardingPending
	d.AppIcon = s.AppIcon
	for _, it := range hosts.Status().Items {
		if it.Enabled {
			d.Hosts++
		}
	}
	d.Routing.Log = nil
	return d
}

func autobestStatus(s app.Settings) M {
	times, _ := zapret.ParseAutobestTimes(s.AutobestTimes)
	if len(times) == 0 && s.AutobestTime != "" {
		times = []string{s.AutobestTime}
	}
	days, _ := zapret.ParseAutobestDays(s.AutobestDays)
	next := zapret.AutobestNext(time.Now(), times, s.AutobestIntervalH, days)
	var nextUnix int64
	if !next.IsZero() {
		nextUnix = next.Unix()
	}
	return M{"time": s.AutobestTime, "times": strings.Join(times, ","),
		"interval_h": s.AutobestIntervalH, "days": s.AutobestDays,
		"slots": zapret.AutobestSlots(times, s.AutobestIntervalH),
		"next":  nextUnix, "mode": s.AutobestMode,
		"last": zapret.AutoLastGet(), "log": zapret.AutoLogGet()}
}

func TestStatus() M {
	j := app.JobState("strategy_test")
	has := M{}
	for _, k := range zapret.TestKeys() {
		has[k] = zapret.LoadResults(k) != nil
	}
	s := app.S()
	return M{"running": j.Running, "job": j, "has": has, "custom": zapret.CustomTest(),
		"gv_ids": zapret.GVideoIDs(), "yt_names": zapret.YoutubeList(),
		"gv_want": s.GVideo, "ipid_want": s.Ipid,
		"auto": autobestStatus(s)}
}
