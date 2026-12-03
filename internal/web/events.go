package web

import (
	"github.com/zapretmanager/zmwin/internal/app"
)

// noteEvent records a successful panel action in the events journal (the
// dashboard events card, П11). Job-based commands are skipped — jobs
// journal their own start and result; read-only commands are not in the
// map and are skipped too. For *_action commands the label is looked up
// per action first, then per command.
var eventLabels = map[string]string{
	"zapret_action:start":    "Zapret запущен",
	"zapret_action:stop":     "Zapret остановлен",
	"zapret_action:restart":  "Zapret перезапущен",
	"z2_action:start":        "Zapret2 запущен",
	"z2_action:stop":         "Zapret2 остановлен",
	"strategy_set":           "Смена стратегии Zapret",
	"discord_set":            "Смена стратегии Discord",
	"game_set":               "Смена игровой стратегии",
	"game_xtreme":            "Игровой режим Xtreme переключён",
	"opt_set":                "Изменение параметров стратегии",
	"nfqws_opt_set":          "Стратегия изменена вручную",
	"youtube_quic_set":       "QUIC для YouTube переключён",
	"ports_set":              "Изменение портов Zapret",
	"z2_opt_set":             "Стратегия Zapret2 изменена вручную",
	"z2_ports_set":           "Изменение портов Zapret2",
	"z2_list_set":            "Изменение списка стратегий Zapret2",
	"z2_list_default":        "Zapret2: восстановлен стандартный набор",
	"z2_config_rollback":     "Откат конфигурации Zapret2",
	"z2_blob_set":            "Изменение блобов Zapret2",
	"list_set":               "Изменение списка доменов",
	"list_restore":           "Список доменов восстановлен",
	"excl_auto":              "Настройка автообновления списка исключений",
	"autobest_set":           "Настройка ночного автоподбора",
	"autobest_clear":         "Журнал автоподбора очищен",
	"doh_enable":             "DoH включён/выключен",
	"doh_set":                "Смена DoH-сервера",
	"doh_mode":               "Смена режима DoH",
	"doh_force":              "DoH: принудительный режим переключён",
	"doh_bootstrap":          "DoH: Bootstrap DNS изменён",
	"doh_failover_set":       "DoH: настройка автопереключения",
	"doh_own_set":            "DoH: свои серверы изменены",
	"hosts_toggle":           "hosts: блок включён/выключен",
	"hosts_auto":             "hosts: суточное автообновление переключено",
	"hosts_reset":            "hosts сброшен к исходному",
	"hosts_file_set":         "hosts изменён вручную",
	"hosts_geohide":          "hosts: замена списка GeoHide/MALW",
	"rt_action:start":        "Маршрутизация запущена",
	"rt_action:stop":         "Маршрутизация остановлена",
	"rt_action:restart":      "Маршрутизация перезапущена",
	"rt_action:refresh_subs": "Подписки маршрутизации обновлены",
	"rt_section_delete":      "Секция маршрутизации удалена",
	"rt_section_move":        "Секция маршрутизации перемещена",
	"rt_globals":             "Глобальные настройки маршрутизации изменены",
	"rt_select":              "Выбор узла маршрутизации",
	"vpn_select":             "Выбор сервера VPN",
	"vpn_delete":             "Подписка VPN удалена",
	"vpn_sub_toggle":         "Подписка VPN переключена",
	"vpn_auto":               "Автообновление подписок VPN изменено",
	"rt_mixomo_set":          "Конфигурация Mixomo изменена",
	"tg_action":              "TG WS Proxy: старт/стоп",
	"tg_config":              "TG WS Proxy: настройки изменены",
	"tg_restart_all":         "TG WS Proxy: перезапущены все",
	"awg_tunnel:start":       "Туннель AmneziaWG запущен",
	"awg_tunnel:stop":        "Туннель AmneziaWG остановлен",
	"awg_tunnel:delete":      "Туннель AmneziaWG удалён",
	"awg_tunnel:full_on":     "Туннель AmneziaWG: полный маршрут включён",
	"awg_tunnel:full_off":    "Туннель AmneziaWG: полный маршрут выключен",
	"awg_conf_set":           "Конфигурация туннеля изменена",
	"awg_fix_set":            "Автопочинка WARP: интервал изменён",
	"awg_fix_skip":           "Автопочинка WARP: пропуск туннеля",
	"awg_fix_reset":          "Автопочинка WARP: сброс состояния",
	"bt_action:start":        "ByeTube запущен",
	"bt_action:stop":         "ByeTube остановлен",
	"bt_config":              "ByeTube: настройки изменены",
	"bt_auto":                "ByeTube: ежедневный автоподбор переключён",
	"quic_toggle":            "Блокировка QUIC переключена",
	"ipv6_toggle":            "IPv6 в Zapret переключён",
	"expert_toggle":          "Expert mode переключён",
	"mirror_set":             "Зеркало GitHub изменено",
	"backup_create":          "Создана резервная копия настроек",
	"backup_delete":          "Резервная копия удалена",
	"style_preset_save":      "Сохранён профиль стиля",
	"style_preset_delete":    "Профиль стиля удалён",
	"upd_set":                "Расписание обновлений изменено",
}

func noteEvent(name string, a Args, res any) {
	if m, ok := res.(M); ok {
		if _, isJob := m["job"]; isJob {
			return // jobs journal themselves
		}
	}
	label := ""
	if act := a.S("action"); act != "" {
		label = eventLabels[name+":"+act]
	}
	if label == "" {
		label = eventLabels[name]
	}
	if label == "" {
		return
	}
	app.Event("action", label)
}
