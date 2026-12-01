package byetube

import (
	"os"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// P12: ежедневный автоподбор ByeDPI — вердикт прогона и расписание.

func TestDecideAuto(t *testing.T) {
	cases := []struct {
		name                 string
		best, cur            string
		bestOK, curOK, total int
		apply                bool
	}{
		{"leader is current", "-a1", "-a1", 10, 10, 12, false},
		{"nothing opens", "-a2", "-a1", 0, 0, 12, false},
		{"noise margin", "-a2", "-a1", 11, 10, 12, false}, // +1 < need(12)=2
		{"clearly better", "-a2", "-a1", 12, 9, 12, true}, // +3 >= 2
		{"current untested, leader works", "-a2", "-x9", 8, -1, 12, true},
		{"current untested, leader dead", "-a2", "-x9", 0, -1, 12, false},
		{"big total margin", "-a2", "-a1", 90, 86, 100, false}, // +4 < need(100)=5
		{"big total clear win", "-a2", "-a1", 90, 84, 100, true},
	}
	for _, c := range cases {
		apply, _ := decideAuto(c.best, c.cur, c.bestOK, c.curOK, c.total)
		if apply != c.apply {
			t.Errorf("%s: decideAuto = %v, want %v", c.name, apply, c.apply)
		}
	}
}

func TestAutoDue(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set ZM_BASE")
	}
	app.EnsureDirs()
	_ = kv.Save(&Config{Enabled: true, Port: 1088, Opts: Presets[0].Opts, UseDefault: true, PAC: true})
	if err := SetAuto(true); err != nil {
		t.Fatalf("SetAuto(true): %v", err)
	}
	c := load()
	if !c.AutoOn || c.AutoMin < 5 || c.AutoMin > 54 {
		t.Fatalf("auto state after enable: %+v", c)
	}
	at := time.Date(2026, 12, 2, 4, c.AutoMin, 0, 0, time.Local)
	if !Due(at) {
		t.Error("Due must fire at 04:AutoMin before any run")
	}
	if Due(at.Add(time.Minute)) {
		t.Error("Due must not fire a minute later")
	}
	if Due(time.Date(2026, 12, 2, 5, c.AutoMin, 0, 0, time.Local)) {
		t.Error("Due must not fire at 05:MM")
	}
	// a run today (even a failed one) blocks a second run the same day
	c.AutoLast = at.Add(-time.Hour).Unix()
	_ = kv.Save(&c)
	if Due(at) {
		t.Error("Due must not fire twice a day")
	}
	if !Due(at.Add(24 * time.Hour)) {
		t.Error("Due must fire again the next day")
	}
	if err := SetAuto(false); err != nil {
		t.Fatalf("SetAuto(false): %v", err)
	}
	c = load()
	c.AutoLast = 0
	_ = kv.Save(&c)
	if Due(at) {
		t.Error("Due must not fire while off")
	}
	// ByeTube itself off — no autopick either
	_ = kv.Save(&Config{Enabled: false, AutoOn: true, AutoMin: c.AutoMin})
	if Due(at) {
		t.Error("Due must not fire while ByeTube is disabled")
	}
}

func TestAutoLogCap(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set ZM_BASE")
	}
	app.EnsureDirs()
	_ = autoLogKV.Save(&[]AutoEntry{})
	for i := 0; i < autoLogMax+3; i++ {
		pushAutoLog(AutoEntry{At: int64(1000 + i), Result: "kept"})
	}
	log := AutoLog()
	if len(log) != autoLogMax {
		t.Fatalf("journal depth = %d, want %d", len(log), autoLogMax)
	}
	if log[0].At != int64(1000+autoLogMax+2) {
		t.Errorf("journal must be newest-first, head at = %d", log[0].At)
	}
}
