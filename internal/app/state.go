package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

// ErrDirectAll is returned by component start paths while the global
// «Всё напрямую» mode is on (router 5.071): settings stay untouched,
// nothing circumvents anything until the mode is switched off.
var ErrDirectAll = fmt.Errorf("включён режим «Всё напрямую» — выключите его на дашборде, чтобы запускать компоненты")

// Settings is the manager's persistent configuration (the router keeps the same knobs in UCI
// /etc/config/zapret and flag files under /opt/zapret-manager-luci).
type Settings struct {
	ConsoleAccess bool `json:"console_access,omitempty"`
	// Zapret (winws)
	ZapretEnabled bool   `json:"zapret_enabled"`
	PortsTCP      string `json:"ports_tcp"`
	PortsUDP      string `json:"ports_udp"`
	PortsManual   bool   `json:"ports_manual"`  // ports set by hand: no strategy sync (router: zapret.ports.manual flag file)
	PortsOwnTCP   string `json:"ports_own_tcp"` // user's own ports, kept across strategies (router: zapret.ports.own)
	PortsOwnUDP   string `json:"ports_own_udp"`
	PortsOwnSet   bool   `json:"ports_own_set"` // own ports captured at least once (router: zapret.ports.own exists)
	DisableIPv6   bool   `json:"disable_ipv6"`
	FlowsealName  string `json:"flowseal_name"`
	YvOff         bool   `json:"yv_off"`
	DvOff         bool   `json:"dv_off"`
	RknOn         bool   `json:"rkn_on"`
	DohOn         bool   `json:"doh_on"` // #DoH block in the strategy (router: zapret_opt_set doh:on)
	GVideo        int    `json:"gvideo"` // #gvideoN block in the strategy, 0 = off (router: zapret_opt_set gv:N)
	Ipid          string `json:"ipid"`   // --ip-id=zero in the YouTube profile: "" = never set (no sync), "on"/"off" (router: zapret_ipid flag file)
	Expert        bool   `json:"expert"`
	ZapretVersion string `json:"zapret_version"`
	// Game Xtreme restore data (router: /opt/zapret/tmp/GvXtreme)
	XtremeBackup []string `json:"xtreme_backup,omitempty"`

	// Zapret2 (winws2)
	Zapret2Enabled bool   `json:"zapret2_enabled"`
	Zapret2Version string `json:"zapret2_version"`
	Flowseal2Name  string `json:"flowseal2_name"` // applied Flowseal 2.0.0 strategy (Zapret2 contour)
	YoutubeWS      string `json:"youtube_ws"`     // Flowseal Youtube WS mode: "" = ws-disorder (2.0.0 default), off|ws-fake|ws-disorder2

	// Schedules
	ExclAuto          string `json:"excl_auto"`                     // off|h2|h4|h6|h12
	AutobestTime      string `json:"autobest_time"`                 // legacy first HH:MM or ""
	AutobestTimes     string `json:"autobest_times,omitempty"`      // comma HH:MM list
	AutobestIntervalH int    `json:"autobest_interval_h,omitempty"` // every N hours from first time, 0=off
	AutobestDays      string `json:"autobest_days,omitempty"`       // comma 1-7 Mon-Sun, ""=all
	AutobestMode      string `json:"autobest_mode"`                 // v|flowseal|v_flowseal

	// Platform (П11)
	DirectAll    bool   `json:"direct_all"`     // global «Всё напрямую» kill-switch (router 5.071)
	HostMode     string `json:"host_mode"`      // 1.3.5: "console" | "service" | "" (derived from the service state)
	UpdCheckH    int    `json:"upd_check_h"`    // version check interval in hours: 0 = only on panel open, else 6|12|24 (router 4.68)
	NightUpd     bool   `json:"night_upd"`      // nightly auto-update of panel + components with a journal (router 4.61)
	NightUpdTime string `json:"night_upd_time"` // HH:MM

	// UI
	PingOverlay       PingOverlay  `json:"ping_overlay"`
	AppIcon           string       `json:"app_icon,omitempty"`
	Theme             string       `json:"theme"`
	ThemePalette      ThemePalette `json:"theme_palette,omitempty"`
	Mirror            string       `json:"mirror"` // GitHub proxy prefix ("" = direct)
	Port              int          `json:"port"`
	UIMode            string       `json:"ui_mode"`
	OnboardingPending bool         `json:"onboarding_pending,omitempty"`
}

// ThemePalette stores user-selected colors and corner roundness for the shared UI.
type ThemePalette struct {
	Background        string `json:"background,omitempty"`
	Panel             string `json:"panel,omitempty"`
	Sidebar           string `json:"sidebar,omitempty"`
	Text              string `json:"text,omitempty"`
	Muted             string `json:"muted,omitempty"`
	Accent            string `json:"accent,omitempty"`
	Border            string `json:"border,omitempty"`
	Radius            int    `json:"radius,omitempty"`
	Backdrop          string `json:"backdrop,omitempty"`
	Font              string `json:"font,omitempty"`
	CustomFont        string `json:"custom_font,omitempty"`
	FontSize          int    `json:"font_size,omitempty"`
	LineHeight        int    `json:"line_height,omitempty"`
	LetterSpacing     int    `json:"letter_spacing,omitempty"`
	BlockLayout       string `json:"block_layout,omitempty"`
	BackgroundScale   int    `json:"background_scale,omitempty"`
	SidebarPosition   string `json:"sidebar_position,omitempty"`
	Media             string `json:"media,omitempty"`
	MediaOpacity      int    `json:"media_opacity,omitempty"`
	Glass             bool   `json:"glass,omitempty"`
	PanelTransparency int    `json:"panel_transparency,omitempty"`
	Compact           bool   `json:"compact,omitempty"`
}

// DefaultThemeAppearance returns the appearance of a fresh installation.
func DefaultThemeAppearance() (string, ThemePalette) {
	s := defaultSettings()
	return s.Theme, s.ThemePalette
}
func defaultSettings() Settings {
	return Settings{
		PortsTCP:     "80,443",
		PortsUDP:     "443",
		DisableIPv6:  true,
		ExclAuto:     "off",
		AutobestMode: "v_flowseal",
		Theme:        "dark", // a stored "auto" is an explicit system-theme preference
		Port:         DefaultPort,
		NightUpdTime: "04:40",
		UIMode:       "advanced",
		AppIcon:      DefaultAppIcon,
	}
}

var (
	setMu sync.Mutex
	cur   *Settings
)

func settingsPath() string { return P("state", "settings.json") }

// InitializeUIMode records whether the shared data root is a first install
// before EnsureDirs or the installer creates new files. A prior settings file
// or any existing data marks a legacy install; legacy installs stay Advanced.
// A clean install persists onboarding state so it survives service restarts.
func InitializeUIMode() error {
	if Exists(settingsPath()) {
		return nil
	}
	entries, err := os.ReadDir(Base)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("не удалось определить, является ли установка новой: %w", err)
	}
	fresh := os.IsNotExist(err) || len(entries) == 0
	_, err = UpdateChecked(func(s *Settings) {
		if fresh {
			s.UIMode = ""
			s.OnboardingPending = true
			return
		}
		s.UIMode = "advanced"
		s.OnboardingPending = false
	})
	return err
}

// SetUIMode saves a supported presentation mode and completes first-run onboarding.
func SetUIMode(mode string) error {
	if mode != "simple" && mode != "advanced" {
		return fmt.Errorf("неизвестный режим интерфейса: %q", mode)
	}
	_, err := UpdateChecked(func(s *Settings) {
		s.UIMode = mode
		s.OnboardingPending = false
	})
	return err
}

// S returns a copy of the current settings.
func S() Settings {
	setMu.Lock()
	defer setMu.Unlock()
	loadLocked()
	return *cur
}

// Update preserves the legacy best-effort runtime contract. Callers which
// report persistence success must use UpdateChecked instead. In particular,
// existing stop/kill-switch callers rely on an in-memory update even when
// the disk is unavailable.
func Update(fn func(s *Settings)) Settings {
	s, err := updateSettings(fn, true)
	if err != nil {
		Logf("settings: %v (изменение только в памяти)", err)
	}
	return s
}

// UpdateChecked publishes a settings change only after it has been saved.
// On failure the previous settings remain active and the error reaches the caller.
func UpdateChecked(fn func(s *Settings)) (Settings, error) {
	return updateSettings(fn, false)
}

func updateSettings(fn func(s *Settings), keepRuntimeOnError bool) (Settings, error) {
	setMu.Lock()
	defer setMu.Unlock()
	loadLocked()
	next := *cur
	// A shallow copy would share the mutable strategy backup with cur.
	next.XtremeBackup = append([]string(nil), cur.XtremeBackup...)
	fn(&next)
	b, err := json.MarshalIndent(&next, "", "  ")
	if err == nil {
		err = WriteFileAtomic(settingsPath(), b)
	}
	if err != nil {
		if keepRuntimeOnError {
			cur = &next
		}
		return *cur, fmt.Errorf("не удалось сохранить настройки: %w", err)
	}
	cur = &next
	return *cur, nil
}

// ReloadSettings drops the cached settings so the next S()/Update re-reads
// settings.json from disk (a backup restore replaces the file wholesale).
func ReloadSettings() {
	setMu.Lock()
	defer setMu.Unlock()
	cur = nil
}

func loadLocked() {
	if cur != nil {
		return
	}
	s := defaultSettings()
	if b, err := os.ReadFile(settingsPath()); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			corrupt := settingsPath() + ".corrupt"
			if werr := WriteFileAtomic(corrupt, b); werr != nil {
				Logf("settings: corrupt file, backup failed: %v", werr)
			} else {
				Logf("settings: corrupt file preserved at %s: %v", corrupt, err)
			}
			s = defaultSettings()
		}
	}
	// Older or partial backups can contain an empty theme. Preserve every
	// explicit supported choice, including "auto"; only unset means default.
	if s.Theme == "" {
		s.Theme = defaultSettings().Theme
	}
	if s.Port == 0 {
		s.Port = DefaultPort
	}
	if s.OnboardingPending {
		s.UIMode = ""
	} else if s.UIMode != "simple" && s.UIMode != "advanced" {
		s.UIMode = "advanced"
	}
	s.AppIcon = NormalizeAppIcon(s.AppIcon)
	cur = &s
}

// KV is a tiny JSON key-value store for module state that doesn't belong in Settings.
type KV struct {
	path string
	mu   sync.Mutex
}

func NewKV(name string) *KV { return &KV{path: P("state", name+".json")} }

func (k *KV) Load(v any) { _ = k.LoadChecked(v) }

// LoadChecked preserves defaults on first use. Callers must discard v on
// error because encoding/json may have assigned some fields before failing.
func (k *KV) LoadChecked(v any) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	b, err := os.ReadFile(k.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return fmt.Errorf("пустое состояние модуля")
	}
	return json.Unmarshal(b, v)
}

func (k *KV) Save(v any) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(k.path, b)
}
