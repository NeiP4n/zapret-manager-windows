package main

import (
	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/ctl"
)

// Tray backends (1.3.6, part D): the companion in the user session
// reaches the host through the control pipe; the console host serves
// its own tray in-process — same menu model, same commands, and in
// service mode the pipe executes through the very functions the panel
// API uses, so the two front-ends cannot drift apart.

type trayBackend interface {
	Status() (ctl.Status, bool) // bool = state known (channel reachable)
	Do(cmd string) bool
	Icon() (string, bool)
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

func (pipeBackend) Icon() (string, bool) {
	resp, err := ctl.Call(ctl.Request{Cmd: ctl.CmdAppIcon})
	if err != nil || !resp.OK || resp.Status == nil || !app.ValidAppIcon(resp.Status.AppIcon) {
		return "", false
	}
	return resp.Status.AppIcon, true
}

type directBackend struct{}

func (directBackend) Icon() (string, bool) { return app.S().AppIcon, true }

func (directBackend) Status() (ctl.Status, bool) { return ctl.HostStatus(), true }

func (directBackend) Do(cmd string) bool {
	_, err := ctl.Execute(cmd)
	return err == nil
}
