package routing

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/astra"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

const astraName = "ASTRA-Desktop"
const datagramName = "ASTRA-UDP"

const soloMode = "astra"

// Standalone changes the runtime policy, never the saved VPN or Zapret
// preferences. Never pass this projection to save().
func (c Config) Standalone() bool {
	return c.Astra.Solo && c.Astra.Scope == "all" && c.astraEnabled()
}
func (c Config) effectiveDesktop() Config {
	if !c.Standalone() {
		return c
	}
	c.TrafficMode = soloMode
	c.VPN.Enabled = c.VPN.Enabled && c.Astra.QUICVPN
	c.VPN.Buckets.Zapret = ""
	c.Sections = nil
	c.Steer.Enabled = false
	return c
}

type AstraSettings struct {
	QUICVPN bool     `json:"quic_vpn,omitempty"`
	Solo    bool     `json:"solo,omitempty"`
	UDP     bool     `json:"udp,omitempty"`
	Scope   string   `json:"scope"`
	Apps    []string `json:"apps,omitempty"`
	TCPOnly bool     `json:"tcp_only,omitempty"`
}

var exeName = regexp.MustCompile(`^[\pL\pN_-][\pL\pN_. +@-]{0,117}\.exe$`)

func (a AstraSettings) normalized() (AstraSettings, error) {
	if a.QUICVPN && (!a.Solo || !a.UDP || a.TCPOnly) {
		return AstraSettings{}, errors.New("для UDP 443 через VPN нужен режим ASTRA для всего ПК без отклонения UDP 443")
	}
	if a.Solo && a.Scope != "all" {
		return AstraSettings{}, errors.New("для самостоятельного режима выберите все приложения")
	}
	if a.Scope == "" && !a.TCPOnly && !a.UDP && len(a.Apps) == 0 {
		return AstraSettings{}, nil
	}
	if a.Scope == "all" && len(a.Apps) == 0 {
		return a, nil
	}
	if a.Scope != "apps" || len(a.Apps) == 0 || len(a.Apps) > 64 {
		return AstraSettings{}, errors.New("укажите от 1 до 64 приложений или выберите все приложения")
	}
	var names []string
	for _, s := range a.Apps {
		s = strings.ToLower(strings.TrimSpace(s))
		if !exeName.MatchString(s) || s == "mihomo.exe" || s == "zapretmanager.exe" || s == "winws.exe" || s == "winws2.exe" {
			return AstraSettings{}, errors.New("нужно имя приложения с расширением .exe без пути, например chrome.exe. Сетевые компоненты Manager выбирать нельзя")
		}
		names = append(names, s)
	}
	a.Apps = sortedUnique(names)
	return a, nil
}

func (c Config) astraEnabled() bool {
	return c.Astra.Scope != "" && !c.Mixomo.Enabled && c.TrafficMode != TrafficModeDirect
}

type desktopState struct {
	relay    *astra.Desktop
	settings AstraSettings
	exit     string
}

var desktop atomic.Pointer[desktopState]

func stopDesktop() {
	if prior := desktop.Swap(nil); prior != nil {
		prior.relay.Close()
		app.Logf("ASTRA: соединения закрыты")
	}
}

// Each generated config gets the relay's ephemeral endpoints, never persisted
// in the user's routing settings. Keep a working instance until a new
// configuration has actually been accepted.
func prepareDesktop(c *Config) (func(bool), error) {
	prior := desktop.Load()
	var relay *astra.Desktop
	if c.astraEnabled() && (c.TrafficMode != TrafficModeVPN || (c.VPN.Enabled && vpnGoodNodes(*c) > 0)) {
		if _, err := c.Astra.normalized(); err != nil {
			return nil, err
		}
		if prior != nil && prior.relay.Running() && prior.settings.UDP == c.Astra.UDP && prior.settings.Solo == c.Astra.Solo && prior.settings.QUICVPN == c.Astra.QUICVPN && (prior.exit == "VPN") == (c.TrafficMode == TrafficModeVPN) {
			relay = prior.relay
		} else {
			var err error
			relay, err = astra.StartTransport(c.Astra.UDP)
			if err != nil {
				return nil, errors.New("ASTRA не удалось открыть локальный порт")
			}
		}
	}
	c.desktop = relay
	return func(ok bool) {
		if !ok {
			if relay != nil && (prior == nil || relay != prior.relay) {
				relay.Close()
			}
			return
		}
		if relay == nil {
			stopDesktop()
			return
		}
		exit := "DIRECT"
		if c.TrafficMode == TrafficModeVPN {
			exit = protectedVPNTarget(c.VPN.Enabled && vpnGoodNodes(*c) > 0)
		}
		next := &desktopState{relay, c.Astra, exit}
		if old := desktop.Swap(next); old != nil && old.relay != relay {
			old.relay.Close()
		}
	}, nil
}

// Order matters. All existing exclusions, protected buckets, sections and
// WARP routes win. Never substitute DIRECT for the previous final outbound.
func addDesktop(c Config, m M, proxies *[]M, rules *[]string, exit string, vpnLive bool) error {
	if !c.astraEnabled() || exit == "REJECT" {
		return nil
	}
	a, err := c.Astra.normalized()
	if err != nil {
		return err
	}
	d := c.desktop
	if d == nil {
		if live := desktop.Load(); live != nil {
			d = live.relay
		}
	}
	if !d.Running() {
		return errors.New("локальный транспорт ASTRA не запущен")
	}
	*proxies = append(*proxies, M{"name": astraName, "type": "http", "server": "127.0.0.1", "port": d.Port, "username": "astra", "password": d.Password})
	// This inbound is pinned to one outbound. It cannot re-enter the rules.
	m["listeners"] = []M{{"name": "astra-egress", "type": "socks", "listen": "127.0.0.1", "port": d.ExitPort, "udp": false, "proxy": exit, "users": []M{{"username": "astra", "password": d.ExitPassword}}}}
	udpExit := exit
	if a.QUICVPN {
		udpExit = protectedVPNTarget(vpnLive)
	}
	if a.UDP && udpExit != "REJECT" {
		if d.UDP == nil {
			return errors.New("транспорт UDP ASTRA не запущен")
		}
		port, ep := d.UDP.Ports()
		*proxies = append(*proxies, M{"name": datagramName, "type": "ss", "server": "127.0.0.1", "port": port, "cipher": "aes-128-gcm", "password": d.UDP.Password, "udp": true})
		m["listeners"] = append(m["listeners"].([]M), M{"name": "astra-datagram-egress", "type": "shadowsocks", "listen": "127.0.0.1", "port": ep, "cipher": "aes-128-gcm", "password": d.UDP.Password, "udp": true, "proxy": udpExit})
	}
	m["find-process-mode"] = "always"
	for _, exe := range []string{"ZapretManager.exe", "mihomo.exe", "winws.exe", "winws2.exe"} {
		*rules = append(*rules, "PROCESS-NAME,"+exe+","+exit)
	}
	if a.Scope == "all" {
		if a.TCPOnly {
			*rules = append(*rules, "AND,((NETWORK,UDP),(DST-PORT,443)),REJECT")
		}
		*rules = append(*rules, "NETWORK,TCP,"+astraName)
		if a.QUICVPN {
			// Only UDP/443 enters this relay. Never retry a missing VPN via MATCH.
			target := datagramName
			if !vpnLive {
				target = "REJECT"
			}
			*rules = append(*rules, "AND,((NETWORK,UDP),(DST-PORT,443)),"+target)
		} else if a.UDP {
			*rules = append(*rules, "NETWORK,UDP,"+datagramName)
		}
	} else {
		for _, exe := range a.Apps {
			if a.TCPOnly {
				*rules = append(*rules, "AND,((PROCESS-NAME,"+exe+"),(NETWORK,UDP),(DST-PORT,443)),REJECT")
			}
			*rules = append(*rules, "AND,((PROCESS-NAME,"+exe+"),(NETWORK,TCP)),"+astraName)
			if a.UDP {
				*rules = append(*rules, "AND,((PROCESS-NAME,"+exe+"),(NETWORK,UDP)),"+datagramName)
			}
		}
	}
	return nil
}

func explainDesktop(c Config, prog string, live bool, r *Explain) bool {
	if !c.astraEnabled() || c.TrafficMode == TrafficModeVPN && !live {
		return false
	}
	name := strings.ToLower(prog)
	if c.Astra.Scope != "all" && !slices.Contains(c.Astra.Apps, name) {
		return false
	}
	switch name {
	case "zapretmanager.exe", "mihomo.exe", "winws.exe", "winws2.exe":
		return false
	}
	r.Winner = "astra"
	r.Route = "ASTRA → напрямую"
	if c.TrafficMode == TrafficModeVPN {
		r.Route = "ASTRA → VPN"
	}
	r.Reason = "План для TCP. Для прочих протоколов действует обычный маршрут."
	if c.Astra.TCPOnly {
		r.Reason = "План для TCP. UDP на порт 443 отклоняется, остальной UDP сохраняет обычный маршрут."
	}
	if c.Astra.UDP {
		r.Reason = "План для TCP и UDP, включая QUIC."
		if c.Astra.TCPOnly {
			r.Reason = "План для TCP и UDP. UDP на порт 443 отклоняется."
		}
	}
	if c.Astra.QUICVPN {
		r.Reason = "TCP через ASTRA напрямую. UDP 443 через ASTRA и VPN. Остальной UDP напрямую."
		if !live {
			r.Reason = "TCP через ASTRA напрямую. UDP 443 заблокирован до восстановления группы VPN."
		}
	}
	return true
}

// Return executable names only. Do not copy addresses, paths or connection IDs into the panel.
func desktopPrograms(ctx context.Context) ([]string, error) {
	var snap struct {
		Connections []struct {
			Chains   []string `json:"chains"`
			Metadata struct {
				Process string `json:"process"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if err := doCtrl(ctx, 1300*time.Millisecond, "GET", "/connections", nil, &snap); err != nil {
		return nil, err
	}
	var programs []string
	for _, conn := range snap.Connections {
		if slices.Contains(conn.Chains, astraName) || slices.Contains(conn.Chains, datagramName) {
			if name := bucketBase(conn.Metadata.Process); name != "" {
				programs = append(programs, name)
			}
		}
	}
	return sortedUnique(programs), nil
}

func DesktopStatus(ctx context.Context) M {
	c, err := loadChecked()
	if err != nil {
		return M{"unavailable": "Не удалось прочитать настройки маршрутов"}
	}
	st := M{"saved_vpn": c.TrafficMode == TrafficModeVPN}
	c = c.effectiveDesktop()
	st["settings"] = c.Astra
	st["running"] = false
	st["installed"] = Installed()
	st["vpn"] = c.TrafficMode == TrafficModeVPN || c.Standalone() && c.Astra.QUICVPN && c.VPN.Enabled && vpnGoodNodes(c) > 0
	liveZapret := osx.ProcRunning(zapret.ProcName) || osx.ProcRunning(zapret.Proc2Name)
	st["zapret"] = liveZapret
	switch {
	case c.Standalone() && liveZapret:
		st["reason"] = "Zapret ещё работает. Самостоятельный режим не подтверждён."
	case app.S().DirectAll || c.TrafficMode == TrafficModeDirect:
		st["reason"] = "Выбран прямой режим. Правила ASTRA приостановлены."
	case c.Mixomo.Enabled:
		st["reason"] = "Собственный файл Mixomo управляет маршрутами."
	case !Installed():
		st["reason"] = "Установите Mihomo в разделе маршрутов."
	case c.Standalone() && c.Astra.QUICVPN && (!c.VPN.Enabled || vpnGoodNodes(c) == 0):
		st["reason"] = "Нет группы VPN для UDP 443. Проверьте подписку и примените режим заново."
	case c.TrafficMode == TrafficModeVPN && (!c.VPN.Enabled || vpnGoodNodes(c) == 0):
		st["reason"] = "Нет доступной группы VPN. Прямой выход запрещён."
	case c.Astra.Scope == "":
		st["reason"] = "Выключено"
	default:
		d := desktop.Load()
		if d != nil && d.relay.Running() && EngineRunning() && d.exit != "REJECT" && d.settings.Solo == c.Astra.Solo && d.settings.QUICVPN == c.Astra.QUICVPN && d.settings.UDP == c.Astra.UDP && (d.exit == "VPN") == (c.TrafficMode == TrafficModeVPN) && d.settings.Scope == c.Astra.Scope && d.settings.TCPOnly == c.Astra.TCPOnly && slices.Equal(d.settings.Apps, c.Astra.Apps) {
			programs, err := desktopPrograms(ctx)
			if err != nil {
				st["reason"] = "Контроллер Mihomo не подтвердил состояние. Обновите данные."
				return st
			}
			st["programs"] = programs
			st["running"] = true
			st["metrics"] = d.relay.Metrics()
			st["exit"] = d.exit
			if c.Astra.QUICVPN {
				st["udp443_exit"] = vpnGroup
			}
		} else {
			st["reason"] = "Настройки сохранены. Активный маршрут не подтверждён."
		}
	}
	return st
}

func SetDesktop(ctx context.Context, a AstraSettings, say func(string, ...any)) error {
	a, err := a.normalized()
	if err != nil {
		return err
	}
	routingApplyMu.Lock()
	defer routingApplyMu.Unlock()
	if err = ctx.Err(); err != nil {
		return err
	}
	mu.Lock()
	c, err := loadChecked()
	if err != nil {
		mu.Unlock()
		return errors.New("не удалось прочитать настройки маршрутов")
	}
	old := c.Astra
	c.Astra = a
	if a.Scope != "" {
		switch {
		case !Installed():
			err = errors.New("сначала установите Mihomo")
		case app.S().DirectAll || !c.astraEnabled():
			err = errors.New("сначала отключите прямой режим или собственную конфигурацию Mixomo")
		case a.Solo && (c.Steer.Enabled || slices.ContainsFunc(c.Sections, func(s Section) bool { return s.Enabled })):
			err = errors.New("перед самостоятельным режимом отключите активные разделы Forkozz и Steer")
		case (a.QUICVPN || !a.Solo && c.TrafficMode == TrafficModeVPN) && (!c.VPN.Enabled || vpnGoodNodes(c) == 0):
			err = errors.New("нет группы VPN для выхода ASTRA")
		}
	}
	if err == nil {
		err = save(c)
	}
	mu.Unlock()
	if err != nil {
		return err
	}
	say("==> Проверяем конфигурацию и применяем маршруты ASTRA")
	if old.Solo != a.Solo || old.QUICVPN != a.QUICVPN {
		err = restartLocked(ctx)
	} else {
		err = restartWithSnapshot(RefreshForeign(), true, false, ctx)
	}
	if err == nil && a.Scope != "" {
		live := desktop.Load()
		if live == nil || !live.relay.Running() || !EngineRunning() || live.exit == "REJECT" || a.Solo && (live.exit != "DIRECT" || osx.ProcRunning(zapret.ProcName) || osx.ProcRunning(zapret.Proc2Name)) {
			err = errors.New("не удалось подтвердить запрошенный маршрут ASTRA")
		}
	}
	if err == nil {
		say("==> Настройки ASTRA применены")
		return nil
	}
	say("==> Возвращаем предыдущие правила ASTRA")
	mu.Lock()
	latest, restore := loadChecked()
	if restore == nil {
		latest.Astra = old
		restore = save(latest)
	}
	mu.Unlock()
	if restore == nil {
		recoverCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		restore = restartWithSnapshot(RefreshForeign(), true, true, recoverCtx)
	}
	if restore != nil {
		return fmt.Errorf("ASTRA не применена, откат не подтверждён: %w", errors.Join(err, restore))
	}
	return fmt.Errorf("возвращены предыдущие правила: %w", err)
}
