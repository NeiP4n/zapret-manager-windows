package osx

import (
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestRelaunchNotifiesOnlySuccessfulOwnedChild(t *testing.T) {
	old := app.Dev
	app.Dev = true
	defer func() { app.Dev = old }()
	const name = "relaunch-fixture"
	var calls int
	p := &proc{stopCh: make(chan struct{}), spec: ProcSpec{Name: name, Exe: "fixture.exe", OnRelaunch: func(s ProcState) {
		calls++
		if !s.Running || s.Restarts != 1 || !s.Managed {
			t.Errorf("bad relaunch state: %+v", s)
		}
		ProcStop(name) // callback may take the lifecycle lock
	}}}
	procMu.Lock()
	procs[name] = p
	procMu.Unlock()
	defer ProcStop(name)
	if owned, err := p.relaunch(); err != nil || !owned || calls != 1 {
		t.Fatal(owned, err, calls)
	}
	if owned, err := p.relaunch(); err != nil || owned || calls != 1 {
		t.Fatal("stopped child relaunched", err)
	}
}
