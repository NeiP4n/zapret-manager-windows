package osx

import (
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestUnconfirmedStopRetainsInstanceAndRejectsReplacement(t *testing.T) {
	const name = "stop-ack-fixture"
	oldDev := app.Dev
	app.Dev = false
	p := &proc{spec: ProcSpec{Name: name}, running: true, stopCh: make(chan struct{})}
	procMu.Lock()
	procs[name] = p
	procMu.Unlock()
	t.Cleanup(func() {
		procMu.Lock()
		delete(procs, name)
		procMu.Unlock()
		app.Dev = oldDev
	})
	// A running instance without an exit acknowledgement or process
	// handle is intentionally impossible to confirm as stopped.
	for i := 0; i < 2; i++ {
		if err := ProcStopChecked(name); err == nil {
			t.Fatal("unconfirmed stop returned success")
		}
		if st := ProcStatus(name); !st.Managed || !st.Running {
			t.Fatalf("unconfirmed instance disappeared: %+v", st)
		}
	}
	if err := ProcStart(ProcSpec{Name: name}); err == nil {
		t.Fatal("replacement accepted an unconfirmed stop")
	}
	procMu.Lock()
	same := procs[name] == p
	p.running = false // model the exact instance's Wait acknowledgement
	procMu.Unlock()
	if !same { t.Fatal("replacement overwrote the old instance") }
	if err := ProcStopChecked(name); err != nil { t.Fatal(err) }
	if st := ProcStatus(name); st.Managed || st.Running {
		t.Fatalf("confirmed instance not removed: %+v", st)
	}
}
