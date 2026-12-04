package ctl

import (
	"testing"
	"time"
)

func TestPickZapretTarget(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		z1On, z2On, z1Run, z2Run, z2Inst bool
		want                             string
	}{
		{"только zapret2 включён", false, true, false, false, true, "zapret2"},
		{"только zapret включён", true, false, false, false, true, "zapret"},
		{"оба флага, работает zapret", true, true, true, false, true, "zapret"},
		{"оба флага, работает zapret2", true, true, false, true, true, "zapret2"},
		{"оба флага, работает оба — ничья в пользу zapret2", true, true, true, true, true, "zapret2"},
		{"оба флага, не работает ни один — zapret2", true, true, false, false, true, "zapret2"},
		{"всё выключено, zapret2 установлен", false, false, false, false, true, "zapret2"},
		{"всё выключено, zapret2 нет", false, false, false, false, false, "zapret"},
	} {
		if got := PickZapretTarget(tc.z1On, tc.z2On, tc.z1Run, tc.z2Run, tc.z2Inst); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSvcAliveClass(t *testing.T) {
	for state, want := range map[string]int{
		"running": 1, "2": 1, // running + StartPending = alive (НМ1)
		"3": 2, "5": 2, "6": 2, // transitional
		"stopped": 0, "": 0, "7": 0, "unknown": 0, "4": 0,
	} {
		if got := SvcAliveClass(state); got != want {
			t.Errorf("SvcAliveClass(%q) = %d, want %d", state, got, want)
		}
	}
}

func TestCompanionShouldExit(t *testing.T) {
	old := 2 * time.Minute
	for _, tc := range []struct {
		name       string
		facts      HostFacts
		age, trans time.Duration
		streak     int
		want       bool
	}{
		{"grace: мёртвый хост, но прошло 30 c", HostFacts{ServiceState: "stopped"}, 30 * time.Second, 0, 5, false},
		{"служба работает", HostFacts{ServiceState: "running"}, old, 0, 5, false},
		{"StartPending = жив (НМ1)", HostFacts{ServiceState: "2"}, old, 0, 5, false},
		{"панель отвечает — хост жив (консоль)", HostFacts{ServiceState: "", PanelUp: true}, old, 0, 5, false},
		{"переходное состояние в пределах капа", HostFacts{ServiceState: "3"}, old, time.Minute, 5, false},
		{"переходное состояние дольше капа = мёртв", HostFacts{ServiceState: "3"}, old, 6 * time.Minute, 2, true},
		{"мёртв, одна проверка — ещё не выход", HostFacts{ServiceState: "stopped"}, old, 0, 1, false},
		{"мёртв, две проверки подряд — выход", HostFacts{ServiceState: "stopped"}, old, 0, 2, true},
		{"службы нет и панели нет — выход", HostFacts{ServiceState: ""}, old, 0, 3, true},
	} {
		if got := CompanionShouldExit(tc.facts, tc.age, tc.trans, tc.streak); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHostRunAutostart(t *testing.T) {
	exe := `C:\ProgramData\ZapretManager\ZapretManager.exe`
	for _, tc := range []struct {
		name, value string
		want        bool
	}{
		{"запись хоста — вкл", `"` + exe + `"`, true},
		{"записи нет — выкл", "", false},
		{"остаток формы компаньона — честно выкл", `"` + exe + `" tray`, false},
		{"чужой путь — выкл", `"C:\elsewhere\ZapretManager.exe"`, false},
		{"без кавычек — выкл", exe, false},
	} {
		if got := HostRunAutostart(tc.value, exe); got != tc.want {
			t.Errorf("%s: HostRunAutostart(%q) = %v, want %v", tc.name, tc.value, got, tc.want)
		}
	}
}

// stubExecutor replaces executeFn and both Handle deadlines for
// the duration of a test.
func stubExecutor(t *testing.T, fn func(string) (Status, error)) {
	t.Helper()
	oldFn, oldStatus, oldAction := executeFn, statusDeadline, actionDeadline
	executeFn = fn
	statusDeadline = 50 * time.Millisecond
	actionDeadline = 50 * time.Millisecond
	t.Cleanup(func() {
		executeFn, statusDeadline, actionDeadline = oldFn, oldStatus, oldAction
	})
}

// TestHandleStatusDeadlineLight is the 1.3.14 regression test for
// the boot-minute hang: the full status wedges in some subsystem
// (detection scan, the SCM), the exchange must still answer —
// quickly, with the honestly-marked light status — instead of
// outliving the client's own timeout and muting the channel.
func TestHandleStatusDeadlineLight(t *testing.T) {
	stubExecutor(t, func(string) (Status, error) {
		time.Sleep(2 * time.Second)
		return HostStatus(), nil
	})
	start := time.Now()
	resp := Handle(Request{Cmd: CmdStatus})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Handle(status) took %v — the deadline did not fire", elapsed)
	}
	if !resp.OK || resp.Status == nil {
		t.Fatalf("response not OK: %+v", resp)
	}
	if !resp.Status.Light {
		t.Errorf("status must be marked Light: %+v", resp.Status)
	}
	if resp.Status.AutostartKnown {
		t.Errorf("a light status must not claim the autostart fact: %+v", resp.Status)
	}
}

// TestHandleActionDeadline: a wedged action answers an honest
// «слишком долго» inside the client's timeout instead of hanging
// the exchange until the client gives up on its own.
func TestHandleActionDeadline(t *testing.T) {
	stubExecutor(t, func(string) (Status, error) {
		time.Sleep(2 * time.Second)
		return Status{}, nil
	})
	start := time.Now()
	resp := Handle(Request{Cmd: CmdZapretOn})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Handle(zapret_on) took %v — the deadline did not fire", elapsed)
	}
	if resp.OK || resp.Error == "" {
		t.Fatalf("a wedged action must answer an error: %+v", resp)
	}
}

// TestHandleFastPath: a fast executor's answer passes through
// untouched — no Light mark, no error.
func TestHandleFastPath(t *testing.T) {
	want := Status{Host: "service", ZapretName: "Zapret2", ZapretOn: true, Label: "Zapret2: включён · VPN: выключен"}
	stubExecutor(t, func(string) (Status, error) { return want, nil })
	resp := Handle(Request{Cmd: CmdStatus})
	if !resp.OK || resp.Status == nil {
		t.Fatalf("response not OK: %+v", resp)
	}
	if *resp.Status != want {
		t.Errorf("got %+v, want %+v", *resp.Status, want)
	}
}

func TestLightStatusFacts(t *testing.T) {
	st := LightStatus()
	if !st.Light {
		t.Errorf("Light must be set: %+v", st)
	}
	if st.AutostartKnown {
		t.Errorf("a light status never reads the autostart fact: %+v", st)
	}
	if st.Host != "console" || st.ZapretName == "" || st.Label == "" {
		t.Errorf("the cheap facts must be filled: %+v", st)
	}
}

func TestMenuModelLight(t *testing.T) {
	st := Status{Light: true, ZapretName: "Zapret", ZapretOn: true, VPNOn: false,
		Label: "Zapret: включён · VPN: выключен"}
	items := MenuModel(st, true, "")
	if len(items) != 6 {
		t.Fatalf("items = %d, want 6", len(items))
	}
	if items[0].Label != st.Label {
		t.Errorf("status item = %q, want the facts label %q", items[0].Label, st.Label)
	}
	for _, it := range items {
		if it.ID == "open" {
			if !it.Enabled {
				t.Errorf("open must stay enabled: %+v", it)
			}
			continue
		}
		if it.Enabled {
			t.Errorf("light status: item %s must be disabled", it.ID)
		}
	}
	// The checks still show the live facts, read-only.
	if !items[2].Checked {
		t.Errorf("zapret check must mirror the fact: %+v", items[2])
	}
}

func TestMenuModel(t *testing.T) {
	st := Status{ZapretName: "Zapret2", ZapretOn: true, VPNOn: false, Label: "Zapret2: включён · VPN: выключен",
		Autostart: true, AutostartKnown: true}
	items := MenuModel(st, true, "")
	if len(items) != 6 {
		t.Fatalf("items = %d, want 6", len(items))
	}
	if items[2].Label != "Zapret2: включён" || !items[2].Checked {
		t.Errorf("zapret item = %+v", items[2])
	}
	if items[3].Label != "VPN: выключен" || items[3].Checked {
		t.Errorf("vpn item = %+v", items[3])
	}
	if items[4].ID != "autostart" || items[4].Label != "Автозапуск" || !items[4].Checked || !items[4].Enabled {
		t.Errorf("autostart item = %+v", items[4])
	}
	// Unreadable autostart state: the item shows disabled, never a
	// guessed check.
	st.Autostart, st.AutostartKnown = false, false
	items = MenuModel(st, true, "")
	if items[4].Enabled || items[4].Checked {
		t.Errorf("autostart unknown must be disabled+unchecked: %+v", items[4])
	}
	deg := MenuModel(st, false, "")
	if deg[1].ID != "open" || !deg[1].Enabled {
		t.Errorf("degraded: open must stay enabled: %+v", deg[1])
	}
	if deg[0].Label != "Состояние неизвестно" {
		t.Errorf("degraded without note: label = %q", deg[0].Label)
	}
	noted := MenuModel(st, false, "Программа не запущена")
	if noted[0].Label != "Программа не запущена" {
		t.Errorf("degraded with note: label = %q", noted[0].Label)
	}
	for _, it := range deg {
		if it.ID != "open" && it.Enabled {
			t.Errorf("degraded: item %s must be disabled", it.ID)
		}
	}
}
