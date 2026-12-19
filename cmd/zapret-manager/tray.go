package main

import (
	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/ctl"
	"github.com/zapretmanager/zmwin/internal/routing"
)

// Tray backends (1.3.6, part D): the companion in the user session
// reaches the host through the control pipe; the console host serves
// its own tray in-process — same menu model, same commands, and in
// service mode the pipe executes through the very functions the panel
// API uses, so the two front-ends cannot drift apart.

type trayBackend interface {
	Status() (ctl.Status, bool) // bool = state known (channel reachable)
	Do(cmd string) bool
	Overlay() (app.PingOverlay, int, bool)
	Position() (*app.PingPosition, bool)
	Icon() (trayAppearance, bool)
}

type trayAppearance struct {
	Icon    string
	Theme   string
	Palette app.ThemePalette
}

type pipeBackend struct{}

func (pipeBackend) Status() (ctl.Status, bool) {
	resp, err := ctl.Call(ctl.Request{Cmd: ctl.CmdStatus})
	if err != nil || !resp.OK || resp.Status == nil {
		return ctl.Status{}, false
	}
	return *resp.Status, true
}

func (pipeBackend) Do(cmd string) bool {
	resp, err := ctl.Call(ctl.Request{Cmd: cmd})
	return err == nil && resp.OK
}

func (pipeBackend) Icon() (trayAppearance, bool) {
	resp, err := ctl.Call(ctl.Request{Cmd: ctl.CmdAppIcon})
	if err != nil || !resp.OK || resp.Status == nil || !app.ValidAppIcon(resp.Status.AppIcon) {
		return trayAppearance{}, false
	}
	return trayAppearance{resp.Status.AppIcon, resp.Status.TrayTheme, resp.Status.TrayPalette}, true
}

type directBackend struct{}

func (pipeBackend) Position() (*app.PingPosition, bool) {
	resp, err := ctl.Call(ctl.Request{Cmd: ctl.CmdPingPosition})
	if err != nil || !resp.OK || resp.Status == nil {
		return nil, false
	}
	return resp.Status.PingPosition, true
}

func (directBackend) Position() (*app.PingPosition, bool) {
	return app.ReadPingPositionPreview(), true
}

func (directBackend) Icon() (trayAppearance, bool) {
	s := app.S()
	return trayAppearance{s.AppIcon, s.Theme, s.ThemePalette}, true
}

func (directBackend) Status() (ctl.Status, bool) { return ctl.HostStatus(), true }

func (directBackend) Do(cmd string) bool {
	_, err := ctl.Execute(cmd)
	return err == nil
}

func (pipeBackend) Overlay() (app.PingOverlay, int, bool) {
	resp, err := ctl.Call(ctl.Request{Cmd: ctl.CmdPingOverlay})
	if err != nil || !resp.OK || resp.Status == nil {
		return app.PingOverlay{}, 0, false
	}
	return resp.Status.PingOverlay, resp.Status.VPNPing, true
}
func (directBackend) Overlay() (app.PingOverlay, int, bool) {
	cfg := app.S().PingOverlay.Normalized()
	delay := 0
	if cfg.Enabled && cfg.VPNPanel {
		delay = routing.OverlayVPNDelay()
	}
	return cfg, delay, true
}
