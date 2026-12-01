package awg

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// P9: автопочинка WARP (состояние, интервал, попытки, журнал) и SIP-маскировка
// (пара I1/I2, RandomTrailers/DisableCookies в генераторе конфигов).

func fixClean(t *testing.T) {
	t.Helper()
	app.Remove(fixModePath(), fixSkipPath(), fixStatePath(), fixLogPath(), fixLastPath(), fixNoNetPath())
	app.Remove(confPath("warp"))
}

const testWarpConf = "[Interface]\nPrivateKey = aGVsbG8tdGhpcy1pcy1hLWR1bW15LXRlc3Qta2V5IT0=\nAddress = 172.16.0.2\n\n[Peer]\nPublicKey = " + WarpPeer + "\nEndpoint = 162.159.192.1:2408\nAllowedIPs = 0.0.0.0/0\n"

func TestFixMode(t *testing.T) {
	fixClean(t)
	if got := FixMode(); got != "off" {
		t.Errorf("no mode file: %q, want off", got)
	}
	for in, want := range map[string]string{"5": "5", "15": "15", "30": "30", "60": "30", "180": "30", "7": "off", "": "off"} {
		if err := app.WriteText(fixModePath(), in+"\n"); err != nil {
			t.Fatal(err)
		}
		if got := FixMode(); got != want {
			t.Errorf("mode file %q: got %q, want %q", in, got, want)
		}
	}
	if err := FixSetMode("7"); err == nil {
		t.Error("FixSetMode(7): want error")
	}
	if err := FixSetMode("off"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fixModePath()); !os.IsNotExist(err) {
		t.Error("FixSetMode(off) must remove the mode file")
	}
}

func TestFixStateRoundtrip(t *testing.T) {
	fixClean(t)
	fixPut(fixEntry{Name: "warp", Since: 100, Tries: 2, Last: 200, Why: "dead"})
	fixPut(fixEntry{Name: "other", Since: 300})
	e, ok := fixGet("warp")
	if !ok || e.Since != 100 || e.Tries != 2 || e.Last != 200 || e.Why != "dead" {
		t.Errorf("get warp: %+v, %v", e, ok)
	}
	if all := fixAll(); len(all) != 2 {
		t.Fatalf("fixAll: %d entries", len(all))
	}
	fixPut(fixEntry{Name: "warp", Since: 100, Tries: 3, Last: 400, Why: "dead"}) // replace, not duplicate
	if all := fixAll(); len(all) != 2 {
		t.Fatalf("after replace: %d entries", len(all))
	}
	fixClear("warp")
	if _, ok := fixGet("warp"); ok {
		t.Error("warp must be cleared")
	}
	fixClear("other")
	if _, err := os.Stat(fixStatePath()); !os.IsNotExist(err) {
		t.Error("empty state must remove the file")
	}
}

func TestFixSkip(t *testing.T) {
	fixClean(t)
	_ = os.MkdirAll(Dir(), 0o755)
	if err := os.WriteFile(confPath("warp"), []byte(testWarpConf), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := FixSetSkip("nope", true); err == nil {
		t.Error("skip of unknown tunnel: want error")
	}
	fixPut(fixEntry{Name: "warp", Since: 1, Tries: 1})
	if err := FixSetSkip("warp", true); err != nil {
		t.Fatal(err)
	}
	if !fixSkipped("warp") {
		t.Error("warp must be skipped")
	}
	if _, ok := fixGet("warp"); ok {
		t.Error("skipping must clear the failure state")
	}
	if err := FixSetSkip("warp", false); err != nil {
		t.Fatal(err)
	}
	if fixSkipped("warp") {
		t.Error("warp must be watched again")
	}
	if _, err := os.Stat(fixSkipPath()); !os.IsNotExist(err) {
		t.Error("empty skip list must remove the file")
	}
}

func TestFixLogTrim(t *testing.T) {
	fixClean(t)
	for i := 0; i < fixLogKeep+5; i++ {
		fixSay("запись %d", i)
	}
	log := fixLogAll()
	if len(log) != fixLogKeep {
		t.Fatalf("log keeps %d, want %d", len(log), fixLogKeep)
	}
	if log[len(log)-1].Text != "запись 24" || log[0].Text != "запись 5" {
		t.Errorf("log window wrong: first %q last %q", log[0].Text, log[len(log)-1].Text)
	}
	st := FixStatus()
	if len(st.Log) != fixLogShow {
		t.Errorf("status log shows %d, want %d", len(st.Log), fixLogShow)
	}
}

func TestFixDue(t *testing.T) {
	now := time.Unix(100000, 0)
	lim := 15
	cases := []struct {
		e    fixEntry
		want bool
	}{
		{fixEntry{Since: now.Unix() - 16*60, Tries: 0, Last: 0}, true},
		{fixEntry{Since: now.Unix() - 10*60, Tries: 0, Last: 0}, false},                 // outage too fresh
		{fixEntry{Since: now.Unix() - 60*60, Tries: 1, Last: now.Unix() - 5*60}, false}, // last attempt too fresh
		{fixEntry{Since: now.Unix() - 60*60, Tries: 1, Last: now.Unix() - 20*60}, true},
		{fixEntry{Since: now.Unix() - 60*60, Tries: fixMaxTries, Last: 0}, false}, // attempts exhausted
		{fixEntry{Since: now.Unix() - 60*60, Tries: fixMaxTries - 1, Last: 0}, true},
	}
	for i, c := range cases {
		if got := fixDue(c.e, now, lim); got != c.want {
			t.Errorf("case %d: fixDue(%+v) = %v, want %v", i, c.e, got, c.want)
		}
	}
}

func TestFixReset(t *testing.T) {
	fixClean(t)
	fixPut(fixEntry{Name: "warp", Since: 500, Tries: fixMaxTries, Last: 900, Why: "dead"})
	FixReset()
	e, ok := fixGet("warp")
	if !ok || e.Tries != 0 || e.Last != 0 || e.Since != 500 {
		t.Errorf("after reset: %+v, %v", e, ok)
	}
}

func TestIsWarpConf(t *testing.T) {
	if !isWarpConf("warp", "[Peer]\nPublicKey = xxx\n") {
		t.Error("name warp must be WARP")
	}
	if !isWarpConf("home", testWarpConf) {
		t.Error("WARP peer key must be WARP under any name")
	}
	if isWarpConf("home", "[Peer]\nPublicKey = aGVsbG8tdGhpcy1pcy1hLWR1bW15LXRlc3Qta2V5IT0=\n") {
		t.Error("foreign peer must not be WARP")
	}
}

func sipDecode(t *testing.T, s string) string {
	t.Helper()
	h, ok := strings.CutPrefix(s, "<b 0x")
	if !ok || !strings.HasSuffix(h, ">") {
		t.Fatalf("not a <b 0x…> packet: %.20q", s)
	}
	b, err := hex.DecodeString(strings.TrimSuffix(h, ">"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSipPair(t *testing.T) {
	i1, i2 := sipPair()
	m1, m2 := sipDecode(t, i1), sipDecode(t, i2)
	if !strings.HasPrefix(m1, "INVITE sip:") {
		t.Errorf("I1 must be an INVITE, got %.30q", m1)
	}
	if !strings.HasPrefix(m2, "SIP/2.0 100 Trying") {
		t.Errorf("I2 must be 100 Trying, got %.30q", m2)
	}
	callOf := func(m string) string {
		for _, l := range strings.Split(m, "\r\n") {
			if strings.HasPrefix(l, "Call-ID: ") {
				return strings.TrimPrefix(l, "Call-ID: ")
			}
		}
		return ""
	}
	if c1, c2 := callOf(m1), callOf(m2); c1 == "" || c1 != c2 {
		t.Errorf("Call-ID must match in the pair: %q vs %q", c1, c2)
	}
}

func TestSipConfFields(t *testing.T) {
	k := &Keys{Priv: "aGVsbG8tdGhpcy1pcy1hLWR1bW15LXRlc3Qta2V5IT0=", Peer: WarpPeer, V4: "172.16.0.2"}
	i1, i2 := sipPair()
	conf := warpConfText(k, Endpoints[0], i1, i2, true)
	for _, want := range []string{"I1 = " + i1, "I2 = " + i2, "RandomTrailers = on", "DisableCookies = on"} {
		if !strings.Contains(conf, want) {
			t.Errorf("SIP conf misses %q", want)
		}
	}
	plain := WarpConfText(k, Endpoints[0], I1("quic"), true)
	for _, bad := range []string{"I2 =", "RandomTrailers", "DisableCookies"} {
		if strings.Contains(plain, bad) {
			t.Errorf("non-SIP conf must not contain %q", bad)
		}
	}
}

func TestSetConfField(t *testing.T) {
	conf := "[Interface]\nPrivateKey = a\n\n[Peer]\nPublicKey = b\nEndpoint = old:1\n"
	got := setConfField(conf, "Endpoint", "new:2")
	if !strings.Contains(got, "Endpoint = new:2") || strings.Contains(got, "old:1") {
		t.Errorf("replace: %q", got)
	}
	got = setConfField(conf, "PersistentKeepalive", "25")
	i := strings.Index(got, "[Peer]")
	if !strings.Contains(got[i:], "PersistentKeepalive = 25") {
		t.Errorf("insert must land in [Peer]: %q", got)
	}
	keys := applyKeys(testWarpConf, &Keys{Priv: "newpriv", Peer: "newpeer", V4: "172.16.0.9", V6: "2606::1"})
	for _, want := range []string{"PrivateKey = newpriv", "PublicKey = newpeer", "Address = 172.16.0.9, 2606::1", "Endpoint = 162.159.192.1:2408"} {
		if !strings.Contains(keys, want) {
			t.Errorf("applyKeys misses %q in %q", want, keys)
		}
	}
}

func TestFixWatched(t *testing.T) {
	fixClean(t)
	_ = os.MkdirAll(Dir(), 0o755)
	if err := os.WriteFile(confPath("warp"), []byte(testWarpConf), 0o600); err != nil {
		t.Fatal(err)
	}
	other := strings.Replace(testWarpConf, WarpPeer, "aGVsbG8tdGhpcy1pcy1hLWR1bW15LXRlc3Qta2V5IT0=", 1)
	if err := os.WriteFile(filepath.Join(Dir(), "home.conf"), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	defer app.Remove(filepath.Join(Dir(), "home.conf"))
	w := fixWatched()
	if len(w) != 1 || w[0] != "warp" {
		t.Errorf("watched: %v, want [warp]", w)
	}
}
