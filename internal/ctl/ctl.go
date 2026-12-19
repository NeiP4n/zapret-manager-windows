// Package ctl is the tray control channel (1.3.6, part D): the host
// serves a fixed command set on a named pipe, the tray companion in the
// user session sends commands, and every command executes through the
// SAME internal functions the panel API uses — the tray is a second,
// tiny front-end over the same core, never a parallel implementation.
// The pipe (not the panel token) is the channel on purpose: the token
// opens the whole panel API to any process that reads it, the pipe
// accepts only the fixed commands below.
package ctl

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/routing"
	"github.com/zapretmanager/zmwin/internal/web"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Commands — the fixed set, nothing else is accepted.
const (
	CmdStatus       = "status"
	CmdPingOverlay  = "ping_overlay"
	CmdPingPosition = "ping_position"
	CmdAppIcon      = "app_icon"
	CmdZapretOn     = "zapret_on"
	CmdZapretOff    = "zapret_off"
	CmdVPNOn        = "vpn_on"
	CmdVPNOff       = "vpn_off"
	CmdShutdown     = "shutdown"
	// 1.3.10: the tray's «Автозапуск» checkbox.
	CmdAutostartOn  = "autostart_on"
	CmdAutostartOff = "autostart_off"
)

// PipeName is the host's control pipe (one host per machine).
const PipeName = `\\.\pipe\ZapretManagerCtl`

// pipeName is what createPipe/Call actually dial. It is a var only
// so the Windows round-trip test can serve a private pipe instead
// of the production name (1.3.11).
var pipeName = PipeName

// ProtocolVersion is the ctl wire version. Requests without it
// (v=0, older companions) are accepted; a newer major version is
// rejected honestly instead of being half-understood.
const ProtocolVersion = 1

type Request struct {
	Cmd     string `json:"cmd"`
	Version int    `json:"v,omitempty"`
}

type Response struct {
	OK      bool    `json:"ok"`
	Version int     `json:"v,omitempty"`
	Error   string  `json:"error,omitempty"`
	Status  *Status `json:"status,omitempty"`
}

// Status is what the tray shows: plain words, live facts.
type Status struct {
	PingPosition *app.PingPosition `json:"ping_position,omitempty"`
	TrayTheme    string            `json:"tray_theme,omitempty"`
	TrayPalette  app.ThemePalette  `json:"tray_palette,omitempty"`
	PingOverlay  app.PingOverlay   `json:"ping_overlay"`
	VPNPing      int               `json:"vpn_ping,omitempty"`
	AppIcon      string            `json:"app_icon,omitempty"`
	Host         string            `json:"host"` // "service" | "console"
	ZapretName   string            `json:"zapret_name"`
	ZapretOn     bool              `json:"zapret_on"`
	VPNOn        bool              `json:"vpn_on"`
	Label        string            `json:"label"`
	// Autostart is the host mode's boot state, read live from the
	// system (1.3.10): the service's start type, or the tray host's
	// logon Run entry. AutostartKnown=false means the fact could not
	// be read — the menu disables the item instead of guessing.
	Autostart      bool `json:"autostart"`
	AutostartKnown bool `json:"autostart_known"`
	// Light marks a status assembled from cheap facts only, because
	// the full status did not fit its deadline (1.3.14): the engine
	// facts are live, but Autostart was not read (AutostartKnown is
	// false) and the menu offers no actions — a companion that does
	// not know this field simply shows the facts, which stay true.
	Light bool `json:"light,omitempty"`
}

// PickZapretTarget decides which engine the tray's single «Zapret»
// item drives (НМ2/Р-13): Zapret2Enabled ⇒ Zapret2; else ZapretEnabled
// ⇒ Zapret; both flags (Expert) ⇒ the one actually running, tie ⇒
// Zapret2; both off ⇒ Zapret2 when installed, else Zapret. Pure.
func PickZapretTarget(z1On, z2On, z1Run, z2Run, z2Installed bool) string {
	switch {
	case z1On && z2On:
		if z1Run && !z2Run {
			return "zapret"
		}
		return "zapret2"
	case z2On:
		return "zapret2"
	case z1On:
		return "zapret"
	case z2Installed:
		return "zapret2"
	default:
		return "zapret"
	}
}

// HostStatus reads the live facts the tray displays. ZapretOn means
// the target engine's flag is on AND its process is actually running —
// the checkbox never claims more than the machine does.
func HostStatus() Status {
	st := statusFacts()
	st.Autostart, st.AutostartKnown = AutostartState()
	return st
}

// statusFacts assembles every status field that is cheap to read:
// the settings copy, the in-memory process table, one config load.
// Until 1.3.14 HostStatus took VPNOn from routing.Status() — the
// whole panel payload, which opens with a foreign-VPN detection
// scan whenever its snapshot is stale (at host start: always), so
// the tray's first status exchanges drowned in startup work and
// the serial pipe muted the channel behind them. routing's
// EngineRunning carries the same fact from the process table.
func statusFacts() Status {
	s := app.S()
	target := PickZapretTarget(s.ZapretEnabled, s.Zapret2Enabled,
		osx.ProcRunning(zapret.ProcName), osx.ProcRunning(zapret.Proc2Name),
		zapret.Installed2())
	st := Status{Host: "console"}
	if app.ServiceMode {
		st.Host = "service"
	}
	if target == "zapret2" {
		st.ZapretName = "Zapret2"
		st.ZapretOn = s.Zapret2Enabled && osx.ProcRunning(zapret.Proc2Name)
	} else {
		st.ZapretName = "Zapret"
		st.ZapretOn = s.ZapretEnabled && osx.ProcRunning(zapret.ProcName)
	}
	cfg := routing.Load()
	st.VPNOn = (!cfg.Standalone() || cfg.Astra.QUICVPN) && cfg.VPN.Enabled && routing.EngineRunning()
	st.Label = st.ZapretName + onOff(st.ZapretOn) + " · VPN" + onOff(st.VPNOn)
	return st
}

// LightStatus is the deadline fallback for CmdStatus (1.3.14): the
// cheap facts, honestly marked — the engine states are live, the
// autostart fact was NOT read (AutostartKnown=false disables that
// menu item instead of guessing), and MenuModel offers no actions
// on a status that had to be assembled in a hurry.
func LightStatus() Status {
	st := statusFacts()
	st.Light = true
	return st
}

// HostRunAutostart interprets the logon Run entry's value for tray
// mode: autostart is on only when the entry raises the HOST itself
// (the no-arg form for the installed exe). A leftover companion-form
// entry ("<exe>" tray) belongs to the service era — it would raise an
// icon with no host behind it, so it honestly reads as off; toggling
// on overwrites it with the host form. Pure.
func HostRunAutostart(value, exe string) bool {
	return value == `"`+exe+`"`
}

// AutostartState reads the REAL autostart state of the current host
// mode from the system, never from a settings flag (1.3.10): service
// mode — the service's start type (Automatic = on; Manual/Disabled =
// off); tray mode — the host's logon Run entry in the interactive
// user's hive. known=false when the fact cannot be read.
func AutostartState() (on, known bool) {
	if app.ServiceMode {
		st, err := osx.ServiceStartType(app.ServiceName)
		if err != nil {
			return false, false
		}
		return st == osx.StartTypeAutomatic, true
	}
	v, err := osx.TrayRunGet()
	if err != nil {
		return false, false
	}
	return HostRunAutostart(v, app.ExePath()), true
}

// SetAutostart flips the current host mode's autostart, executed by
// the HOST (the ctl channel's rule): in service mode the service
// (SYSTEM) changes its own start type through the SCM — off means
// Manual, the service itself keeps running; in tray mode the host
// writes or removes its logon Run entry in the interactive user's
// hive (the 1.3.7 openRunKey path).
func SetAutostart(on bool) error {
	if app.ServiceMode {
		if on {
			return osx.ServiceSetAutomatic(app.ServiceName)
		}
		return osx.ServiceSetManual(app.ServiceName)
	}
	if on {
		return osx.TrayRunSetHost(app.ExePath())
	}
	return osx.TrayRunRemove()
}

func onOff(on bool) string {
	if on {
		return ": включён"
	}
	return ": выключен"
}

// Execute runs one command through the panel's own functions and
// returns the fresh status.
func Execute(cmd string) (Status, error) {
	switch cmd {
	case CmdStatus:
		return HostStatus(), nil
	case CmdPingOverlay:
		cfg := app.S().PingOverlay.Normalized()
		delay := 0
		if cfg.Enabled && cfg.VPNPanel {
			delay = routing.OverlayVPNDelay()
		}
		return Status{PingOverlay: cfg, VPNPing: delay}, nil
	case CmdPingPosition:
		return Status{PingPosition: app.ReadPingPositionPreview()}, nil
	case CmdAppIcon:
		s := app.S()
		return Status{AppIcon: s.AppIcon, TrayTheme: s.Theme, TrayPalette: s.ThemePalette}, nil
	case CmdZapretOn, CmdZapretOff:
		on := cmd == CmdZapretOn
		s := app.S()
		target := PickZapretTarget(s.ZapretEnabled, s.Zapret2Enabled,
			osx.ProcRunning(zapret.ProcName), osx.ProcRunning(zapret.Proc2Name),
			zapret.Installed2())
		var err error
		if target == "zapret2" {
			err = zapret.SetEnabled2(on)
		} else {
			err = zapret.SetEnabled(on)
		}
		if err != nil {
			return HostStatus(), err
		}
		return HostStatus(), nil
	case CmdVPNOn, CmdVPNOff:
		err := routing.VPNEnable(context.Background(), cmd == CmdVPNOn,
			func(format string, a ...any) { app.Logf(format, a...) })
		if err != nil {
			return HostStatus(), err
		}
		return HostStatus(), nil
	case CmdAutostartOn, CmdAutostartOff:
		if err := SetAutostart(cmd == CmdAutostartOn); err != nil {
			return HostStatus(), err
		}
		return HostStatus(), nil
	case CmdShutdown:
		if web.ShutdownAll() == "none" {
			// A foreground `run` host has no self-stop mechanism.
			// Claiming success made the companion remove its icon
			// and quit while the program kept running — the user
			// saw «выключено» over a live system (bughunt 1.3.9/5).
			return HostStatus(), fmt.Errorf("программа запущена в режиме run — из трея её не выключить, закройте её саму")
		}
		// answers first, stops in the background (part C)
		return HostStatus(), nil
	default:
		return Status{}, fmt.Errorf("неизвестная команда канала управления")
	}
}

// executeFn is Execute behind a variable so tests can substitute a
// wedged executor (the routing package stubs its process lister the
// same way).
var executeFn = Execute

// Handle deadlines (1.3.14). A status exchange must be fast: the
// companion's Call gives the whole exchange 30 s and the pipe's
// watchdog reaps a connection at 45 s, so a status that wedges in
// some subsystem (the boot-minute case: detection scans and the SCM
// competing with the engine restarts) used to outlive the client,
// answer into a dead handle and — behind the serial accept loop —
// mute the channel for everyone. Now the status has 5 s to be full;
// past that, Handle answers the light status (cheap live facts,
// honestly marked) and the wedged goroutine finishes into a
// buffered channel nobody reads. Actions legitimately take longer
// (an engine toggle restarts processes), so they get 25 s — still
// inside the client's 30 s, so the tray hears an honest «слишком
// долго» instead of a silent timeout while the command runs on.
var (
	statusDeadline = 5 * time.Second
	actionDeadline = 25 * time.Second
)

// actionMu serializes mutating commands. Connections are served
// concurrently (1.3.14), so without it zapret_on could race
// zapret_off, a repeated command after an action-deadline timeout
// could run beside the still-running first attempt, and shutdown
// could interleave with an engine toggle. The lock is taken inside
// the executor goroutine, so a timed-out action keeps holding it
// until it actually finishes. Read-only commands never take it:
// status must stay answerable while an action runs.
var actionMu sync.Mutex

func isMutating(cmd string) bool {
	switch cmd {
	case CmdZapretOn, CmdZapretOff, CmdVPNOn, CmdVPNOff,
		CmdAutostartOn, CmdAutostartOff, CmdShutdown:
		return true
	}
	return false
}

func isKnown(cmd string) bool {
	switch cmd {
	case CmdStatus, CmdPingOverlay, CmdPingPosition, CmdAppIcon:
		return true
	}
	return isMutating(cmd)
}

// Handle is the pipe server's dispatch: request in, response out.
// A panic in the executor must never take the host down with it:
// it is recovered into an honest error response.
func Handle(req Request) (resp Response) {
	resp.Version = ProtocolVersion
	defer func() {
		if r := recover(); r != nil {
			resp = Response{OK: false, Version: ProtocolVersion,
				Error: fmt.Sprintf("ctl: internal error: %v", r)}
		}
	}()
	if req.Version < 0 || req.Version > ProtocolVersion {
		resp.Error = fmt.Sprintf("ctl: unsupported protocol version %d", req.Version)
		return resp
	}
	if !isKnown(req.Cmd) {
		resp.Error = "ctl: unknown command"
		return resp
	}
	deadline := actionDeadline
	if !isMutating(req.Cmd) {
		deadline = statusDeadline
	}
	type result struct {
		st  Status
		err error
	}
	ch := make(chan result, 1)
	fn := executeFn // capture before the goroutine: no shared-var read inside it
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- result{err: fmt.Errorf("ctl: internal error: %v", r)}
			}
		}()
		if isMutating(req.Cmd) {
			actionMu.Lock()
			defer actionMu.Unlock()
		}
		st, err := fn(req.Cmd)
		ch <- result{st, err}
	}()
	select {
	case r := <-ch:
		resp.OK = r.err == nil
		resp.Status = &r.st
		if r.err != nil {
			resp.Error = r.err.Error()
		}
		return resp
	case <-time.After(deadline):
		if req.Cmd == CmdStatus {
			st := LightStatus()
			resp.OK = true
			resp.Status = &st
			return resp
		}
		resp.Error = "ctl: command timed out, result unknown"
		return resp
	}
}

// ---------------- companion life rules (НМ1/Р-12) ----------------

// SvcAliveClass maps a raw osx.ServiceState value to the companion's
// view: 1 = alive, 2 = transitional (alive, but capped), 0 = not
// alive. osx returns names only for Running/Stopped; transitional
// states arrive as NUMERIC strings of svc.State: "2" StartPending,
// "3" StopPending, "5" ContinuePending, "6" PausePending, "7" Paused.
func SvcAliveClass(state string) int {
	switch strings.TrimSpace(state) {
	case "running", "2":
		return 1
	case "3", "5", "6":
		return 2
	default: // "stopped", "", "7", "unknown", anything unexpected
		return 0
	}
}

// HostFacts is one companion poll: the service state plus the panel
// probe (the panel answering means SOME host is alive — in console
// mode there is no service at all).
type HostFacts struct {
	ServiceState string
	PanelUp      bool
}

const (
	companionGrace      = 90 * time.Second
	transitionalCap     = 5 * time.Minute
	companionDeadStreak = 2
)

// CompanionShouldExit decides whether the tray companion leaves: the
// host is dead when neither the service nor the panel shows life —
// but never inside the start grace period (the service may still be
// rising after logon), never on a single dead reading, and a service
// stuck in a transitional state for over the cap counts as dead.
// Pure — the companion feeds it poll results.
func CompanionShouldExit(f HostFacts, age, transitionalFor time.Duration, deadStreak int) bool {
	if age <= companionGrace {
		return false
	}
	alive := f.PanelUp
	switch SvcAliveClass(f.ServiceState) {
	case 1:
		alive = true
	case 2:
		if transitionalFor <= transitionalCap {
			alive = true
		}
	}
	if alive {
		return false
	}
	return deadStreak >= companionDeadStreak
}

// ---------------- tray menu model ----------------

type MenuItem struct {
	ID      string // status | open | zapret | vpn | autostart | shutdown
	Label   string
	Checked bool
	Enabled bool
}

// MenuModel composes the tray's six items from a status. When the
// channel is unreachable at a live host (reachable=false, D4) the
// toggles disable and only «Открыть панель» works — the tray degrades
// to a shortcut instead of lying about state it cannot read. downNote
// is what the companion itself knows about the host (the panel
// answering, the service's state): «неизвестно» alone as a permanent
// status is a defect (1.3.9) — the user must see whether the program
// is down or only the control channel is.
func MenuModel(st Status, reachable bool, downNote string) []MenuItem {
	if !reachable {
		label := downNote
		if label == "" {
			label = "Состояние неизвестно"
		}
		return []MenuItem{
			{ID: "status", Label: label, Enabled: false},
			{ID: "open", Label: "Открыть панель", Enabled: true},
			{ID: "zapret", Label: "Zapret", Enabled: false},
			{ID: "vpn", Label: "VPN", Enabled: false},
			{ID: "autostart", Label: "Автозапуск", Enabled: false},
			{ID: "shutdown", Label: "Выключить приложение", Enabled: false},
		}
	}
	if st.Light {
		// The facts are live but the full status missed its
		// deadline (1.3.14): show them, offer no actions — a
		// channel that just proved slow does not get to flip
		// engines on a guess. Only the panel opens.
		return []MenuItem{
			{ID: "status", Label: st.Label, Enabled: false},
			{ID: "open", Label: "Открыть панель", Enabled: true},
			{ID: "zapret", Label: st.ZapretName + onOff(st.ZapretOn), Checked: st.ZapretOn, Enabled: false},
			{ID: "vpn", Label: "VPN" + onOff(st.VPNOn), Checked: st.VPNOn, Enabled: false},
			{ID: "autostart", Label: "Автозапуск", Checked: st.Autostart, Enabled: false},
			{ID: "shutdown", Label: "Выключить приложение", Enabled: false},
		}
	}
	return []MenuItem{
		{ID: "status", Label: st.Label, Enabled: false},
		{ID: "open", Label: "Открыть панель", Enabled: true},
		{ID: "zapret", Label: st.ZapretName + onOff(st.ZapretOn), Checked: st.ZapretOn, Enabled: true},
		{ID: "vpn", Label: "VPN" + onOff(st.VPNOn), Checked: st.VPNOn, Enabled: true},
		// The checkbox carries the state; an unreadable state disables
		// the item rather than showing a guessed check (1.3.10).
		{ID: "autostart", Label: "Автозапуск", Checked: st.Autostart, Enabled: st.AutostartKnown},
		{ID: "shutdown", Label: "Выключить приложение", Enabled: true},
	}
}
