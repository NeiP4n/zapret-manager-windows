package doh

import (
	"strings"
	"testing"
	"time"
)

// The doh tests run against a throwaway ZM_BASE (app.Base is fixed at process start):
//
//	ZM_BASE=$(mktemp -d) go test ./internal/doh/

func resetDoH(c Config) {
	save(c)
	clearState()
}

func TestCatalogMatchesRouter(t *testing.T) {
	want := map[string][2]string{
		"google":         {"https://dns.google/dns-query", "8.8.8.8,8.8.4.4,2001:4860:4860::8888,2001:4860:4860::8844"},
		"cloudflare":     {"https://cloudflare-dns.com/dns-query", "1.1.1.1,1.0.0.1,2606:4700:4700::1111,2606:4700:4700::1001"},
		"cloudflare_sec": {"https://security.cloudflare-dns.com/dns-query", "1.1.1.2,1.0.0.2,2606:4700:4700::1112,2606:4700:4700::1002"},
		"cloudflare_fam": {"https://family.cloudflare-dns.com/dns-query", "1.1.1.3,1.0.0.3,2606:4700:4700::1113,2606:4700:4700::1003"},
		"quad9_open":     {"https://dns10.quad9.net/dns-query", "9.9.9.10,149.112.112.10,2620:fe::10,2620:fe::fe:10"},
		"quad9":          {"https://dns.quad9.net/dns-query", "9.9.9.9,149.112.112.112,2620:fe::fe,2620:fe::9"},
		"controld":       {"https://freedns.controld.com/p0", "76.76.2.0,76.76.10.0"},
		"controld_sec":   {"https://freedns.controld.com/p1", "76.76.2.1,76.76.10.1"},
		"controld_fam":   {"https://freedns.controld.com/family", "76.76.2.4,76.76.10.4"},
		"dns4eu":         {"https://unfiltered.joindns4.eu/dns-query", "86.54.11.100,86.54.11.200"},
		"dns4eu_sec":     {"https://protective.joindns4.eu/dns-query", "86.54.11.1,86.54.11.201"},
		"dns4eu_fam":     {"https://child.joindns4.eu/dns-query", "86.54.11.12,86.54.11.212"},
		"yandex":         {"https://common.dot.dns.yandex.net/dns-query", "77.88.8.8,77.88.8.1"},
		"yandex_safe":    {"https://safe.dot.dns.yandex.net/dns-query", "77.88.8.88,77.88.8.2"},
		"yandex_family":  {"https://family.dot.dns.yandex.net/dns-query", "77.88.8.7,77.88.8.3"},
		"xbox":           {"https://xbox-dns.ru/dns-query", ""},
		"comss":          {"https://dns.comss.one/dns-query", ""},
		"dnsai":          {"https://dns.dns-ai.ru/dns-query", ""},
		"bezmezhau":      {"https://sync.bezmezhau.com/dns-query", ""},
		"geohide_eu":     {"https://eu.geohide.ru/dns-query", ""},
		"geohide_us":     {"https://us.geohide.ru/dns-query", ""},
		"malw":           {"https://dns.malw.link/dns-query", ""},
		"webshift":       {"https://d.webshiftvpn.ru/dns-query", ""},
		"dagami":         {"https://dns.dagami.ru/dns-query", ""},
		"magicdns":       {"https://dns.magicdns.ru/dns-query", ""},
		"tamaev":         {"https://tamaev-gifts.xyz/dns-query", ""},
		"zombiez":        {"https://dns.zombiez.ru/dns-query", ""},
		"wlrus":          {"https://dns.wlrus.cfd/dns-query", ""},
		"magicinfo":      {"https://api.magicinfo.art/dns-query", ""},
		"quicbest":       {"https://w.quic.best/dns-query", ""},
	}
	if len(Providers) != len(want) {
		t.Fatalf("catalog size %d, want %d", len(Providers), len(want))
	}
	for _, p := range Providers {
		w, ok := want[p.ID]
		if !ok {
			t.Errorf("unexpected provider %s", p.ID)
			continue
		}
		if p.URL != w[0] || p.Bootstrap != w[1] {
			t.Errorf("%s: got {%s, %s}, want {%s, %s}", p.ID, p.URL, p.Bootstrap, w[0], w[1])
		}
	}
	kind := map[string][2]string{
		"cloudflare": {"plain", "plain"}, "cloudflare_fam": {"family", "plain"},
		"quad9": {"safe", "plain"}, "quad9_open": {"plain", "plain"},
		"yandex_family": {"family", "plain"}, "magicdns": {"", "geo"}, "malw": {"", "geo"},
	}
	for id, k := range kind {
		p, _ := providerByID(id)
		if p.Kind != k[0] || p.Group != k[1] {
			t.Errorf("%s kind/group = %s/%s, want %s/%s", id, p.Kind, p.Group, k[0], k[1])
		}
	}
}

func TestMigrate(t *testing.T) {
	cases := []struct {
		name     string
		in       Config
		wantProv string
		wantOwn  int
	}{
		{"legacy custom joins own", Config{Provider: "custom", CustomURL: "https://dns.example.org/dns-query"}, "https://dns.example.org/dns-query", 1},
		{"custom became catalog", Config{Provider: "custom", CustomURL: "https://dns.comss.one/dns-query"}, "comss", 0},
		{"bezmezhau moved", Config{Provider: "custom", CustomURL: "https://dns.bezmezhau.com/dns-query"}, "bezmezhau", 0},
		{"magicdns api moved", Config{Provider: "custom", CustomURL: "https://api.magicdns.ru/dns-query"}, "magicdns", 0},
		{"geohide.ru closed to comss", Config{Provider: "custom", CustomURL: "https://geohide.ru/dns-query"}, "comss", 0},
		{"zapret.moe closed to comss", Config{Provider: "custom", CustomURL: "https://dns.zapret.moe/dns-query"}, "comss", 0},
		{"dead provider falls back", Config{Provider: "geohide_ru"}, "cloudflare", 0},
		{"alive provider stays", Config{Provider: "yandex_family"}, "yandex_family", 0},
		{"empty custom falls back", Config{Provider: "custom"}, "cloudflare", 0},
	}
	for _, tc := range cases {
		c := tc.in
		migrate(&c)
		if c.Provider != tc.wantProv {
			t.Errorf("%s: provider = %q, want %q", tc.name, c.Provider, tc.wantProv)
		}
		if len(c.Own) != tc.wantOwn {
			t.Errorf("%s: own = %v, want %d entries", tc.name, c.Own, tc.wantOwn)
		}
	}
	// An own entry that became built-in is dropped and its chain slot rewritten to the id.
	c := Config{Provider: "cloudflare",
		Own:   []OwnServer{{URL: "https://dns.comss.one/dns-query", Name: "Мой Comss"}},
		Chain: []string{"https://dns.comss.one/dns-query", "google"}}
	migrate(&c)
	if len(c.Own) != 0 {
		t.Errorf("own not deduped: %v", c.Own)
	}
	if len(c.Chain) != 2 || c.Chain[0] != "comss" || c.Chain[1] != "google" {
		t.Errorf("chain = %v, want [comss google]", c.Chain)
	}
}

func TestValidChain(t *testing.T) {
	got := validChain([]string{"google", "google", "cloudflare", "quad9", "comss", "malw"}, "cloudflare")
	if len(got) != 3 || got[0] != "google" || got[1] != "quad9" || got[2] != "comss" {
		t.Errorf("chain = %v, want [google quad9 comss]", got)
	}
	if got := validChain([]string{"nosuch", "google"}, "cloudflare"); len(got) != 1 || got[0] != "google" {
		t.Errorf("chain with junk = %v", got)
	}
}

func TestOwnSet(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare"})
	for i := 0; i < ownMax; i++ {
		u := "https://dns" + string(rune('a'+i)) + ".example.org/dns-query"
		if err := OwnSet("add", u, "Сервер"); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	if err := OwnSet("add", "https://onemore.example.org/dns-query", ""); err == nil ||
		!strings.Contains(err.Error(), "уже 12") {
		t.Errorf("13th add: err = %v, want the limit error", err)
	}
	// Re-adding an existing URL updates the name instead of failing on the limit.
	if err := OwnSet("add", "https://dnsa.example.org/dns-query", "Переименованный"); err != nil {
		t.Errorf("re-add: %v", err)
	}
	if err := OwnSet("add", "https://dns.comss.one/dns-query", ""); err == nil {
		t.Error("adding a catalog URL must fail")
	}
	if err := OwnSet("add", "http://insecure.example.org/dns-query", ""); err == nil {
		t.Error("an http URL must fail")
	}
	c := load()
	if len(c.Own) != ownMax || ownName(c.Own, "https://dnsa.example.org/dns-query") != "Переименованный" {
		t.Errorf("own = %v", c.Own)
	}
	// Deleting the active server is refused; deleting a chain member cleans the chain.
	save(Config{Mode: "proxy", Provider: "https://dnsa.example.org/dns-query",
		Own: c.Own, Chain: []string{"https://dnsb.example.org/dns-query"}})
	if err := OwnSet("del", "https://dnsa.example.org/dns-query", ""); err == nil {
		t.Error("deleting the active server must fail")
	}
	if err := OwnSet("del", "https://dnsb.example.org/dns-query", ""); err != nil {
		t.Fatalf("del chain member: %v", err)
	}
	c = load()
	if len(c.Chain) != 0 || ownHas(c.Own, "https://dnsb.example.org/dns-query") {
		t.Errorf("after del: chain=%v own=%v", c.Chain, c.Own)
	}
}

func TestBackoff(t *testing.T) {
	for n, want := range map[int]time.Duration{1: 600 * time.Second, 2: 1200 * time.Second, 3: 2400 * time.Second, 4: 4800 * time.Second, 5: 7200 * time.Second, 9: 7200 * time.Second} {
		if got := badWaitN(n); got != want {
			t.Errorf("badWaitN(%d) = %v, want %v", n, got, want)
		}
	}
	now := time.Unix(1_700_000_000, 0)
	st := foState{}
	badMarkAt(&st, "google", now)
	if !badSkipAt(st, "google", now.Add(599*time.Second)) {
		t.Error("must skip inside the backoff window")
	}
	if badSkipAt(st, "google", now.Add(601*time.Second)) {
		t.Error("must not skip after the backoff window")
	}
	badMarkAt(&st, "google", now.Add(601*time.Second))
	if st.Bad["google"].N != 2 {
		t.Errorf("mark count = %d, want 2", st.Bad["google"].N)
	}
	badClear(&st, "google")
	if badSkipAt(st, "google", now) {
		t.Error("cleared mark must not skip")
	}
}

func TestFoCandidates(t *testing.T) {
	got := foCandidates("cloudflare", "google", []string{"cloudflare", "google", "quad9", "comss"})
	if len(got) != 3 || got[0] != "cloudflare" || got[1] != "quad9" || got[2] != "comss" {
		t.Errorf("candidates = %v", got)
	}
	got = foCandidates("cloudflare", "", []string{"google"})
	if len(got) != 2 || got[0] != "cloudflare" || got[1] != "google" {
		t.Errorf("direct-return candidates = %v", got)
	}
}

func TestStrategyDomains(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare"})
	if got := StrategyDomains(); got != "cloudflare-dns.com" {
		t.Errorf("plain = %q", got)
	}
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare", Failover: true, Chain: []string{"google", "comss"}})
	if got := StrategyDomains(); got != "cloudflare-dns.com,dns.google,dns.comss.one" {
		t.Errorf("with chain = %q", got)
	}
	// A subdomain of another listed host is dropped (router rule).
	resetDoH(Config{Mode: "proxy", Provider: "https://common.dot.dns.yandex.net/dns-query",
		Failover: true, Chain: []string{"https://dot.dns.yandex.net/dns-query"}})
	if got := StrategyDomains(); got != "dot.dns.yandex.net" {
		t.Errorf("suffix drop = %q", got)
	}
}

// --- watch state machine (seams faked; no network, no OS) ---

type foFakes struct {
	probe   map[string]bool
	live    bool
	applied []string
	directs int
}

func fakeWatch(t *testing.T, f *foFakes) {
	t.Helper()
	oProbe, oLive, oClock, oReapply, oUp, oApply, oDirect, oSleep :=
		probeFn, localLiveFn, clockBadFn, reapplyFn, proxyUpFn, applyFn, directFn, foSleep
	probeFn = func(ref string) bool { return f.probe[ref] }
	localLiveFn = func() bool { return f.live }
	clockBadFn = func() bool { return false }
	reapplyFn = func() {}
	proxyUpFn = func() bool { return true }
	applyFn = func(ref string) bool { f.applied = append(f.applied, ref); return true }
	directFn = func() { f.directs++ }
	foSleep = func(time.Duration) {}
	t.Cleanup(func() {
		probeFn, localLiveFn, clockBadFn, reapplyFn, proxyUpFn, applyFn, directFn, foSleep =
			oProbe, oLive, oClock, oReapply, oUp, oApply, oDirect, oSleep
	})
}

func TestWatchSwitchToBackup(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare", Enabled: true, Failover: true, Chain: []string{"google"}})
	f := &foFakes{probe: map[string]bool{"cloudflare": false, "google": true}, live: false}
	fakeWatch(t, f)
	now := time.Now()
	watchFailoverAt(now) // first strike — no switch yet
	if st := loadState(); st.Fails != 1 || st.Active != "" {
		t.Fatalf("after 1st: %+v", st)
	}
	watchFailoverAt(now) // second strike — switch
	st := loadState()
	if st.Active != "google" || st.Mode != "backup" || len(f.applied) != 1 || f.applied[0] != "google" {
		t.Fatalf("after 2nd: %+v applied=%v", st, f.applied)
	}
	if len(st.Events) == 0 || !strings.Contains(st.Events[len(st.Events)-1].Text, "переключён на Google") {
		t.Errorf("events = %+v", st.Events)
	}
}

func TestWatchReturnToPref(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare", Enabled: true, Failover: true, Chain: []string{"google"}})
	saveState(foState{Mode: "backup", Active: "google", Since: time.Now().Unix()})
	f := &foFakes{probe: map[string]bool{"cloudflare": true, "google": true}, live: true}
	fakeWatch(t, f)
	now := time.Now()
	watchFailoverAt(now) // pref answers once — not enough
	if st := loadState(); st.Active != "google" || st.Okc != 1 {
		t.Fatalf("after 1st: %+v", st)
	}
	watchFailoverAt(now) // second steady answer — back to pref
	st := loadState()
	if st.Active != "cloudflare" || st.Mode != "normal" || len(f.applied) != 1 || f.applied[0] != "cloudflare" {
		t.Fatalf("after 2nd: %+v applied=%v", st, f.applied)
	}
}

func TestWatchAllDeadDirect(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare", Enabled: true, Failover: true, Direct: true, Chain: []string{"google"}})
	f := &foFakes{probe: map[string]bool{}, live: false}
	fakeWatch(t, f)
	now := time.Now()
	watchFailoverAt(now)
	watchFailoverAt(now) // nobody answers — park on plain DNS
	st := loadState()
	if st.Mode != "direct" || f.directs != 1 {
		t.Fatalf("after 2nd: %+v directs=%d", st, f.directs)
	}
	f.probe["cloudflare"] = true
	watchFailoverAt(now) // pref answers again — DoH returns
	st = loadState()
	if st.Mode != "normal" || st.Active != "cloudflare" {
		t.Fatalf("after return: %+v", st)
	}
}

func TestWatchBadBackoffSkip(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare", Enabled: true, Failover: true, Chain: []string{"google"}})
	now := time.Now()
	saveState(foState{Mode: "normal", Fails: 1, Bad: map[string]badMark{"google": {At: now.Unix(), N: 1}}})
	f := &foFakes{probe: map[string]bool{"cloudflare": false, "google": true}, live: false}
	fakeWatch(t, f)
	watchFailoverAt(now) // google is in backoff — must not be applied
	if len(f.applied) != 0 {
		t.Fatalf("applied = %v, want none (backoff)", f.applied)
	}
	if st := loadState(); st.Active != "" {
		t.Fatalf("active = %q, want still pref", st.Active)
	}
}

// --- failsafe on enable/switch (checked-apply faked) ---

func fakeChecked(t *testing.T, ok func(ref string) bool) {
	t.Helper()
	o := applyCheckedFn
	applyCheckedFn = func(c *Config, ref string) bool { return ok(ref) }
	t.Cleanup(func() { applyCheckedFn = o })
}

func TestFailsafeEnable(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "google"})
	fakeChecked(t, func(string) bool { return false })
	if err := Enable(true); err == nil || !strings.Contains(err.Error(), "DoH выключен") {
		t.Fatalf("enable err = %v", err)
	}
	if c := load(); c.Enabled {
		t.Error("DoH must turn itself off when no server answers")
	}
	fakeChecked(t, func(string) bool { return true })
	if err := Enable(true); err != nil {
		t.Fatalf("enable with a live server: %v", err)
	}
	if c := load(); !c.Enabled {
		t.Error("DoH must stay on with a live server")
	}
}

func TestSetProviderRollbackAndDisable(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare", Enabled: true})
	fakeChecked(t, func(ref string) bool { return ref == "cloudflare" })
	err := SetProvider("google", "")
	if err == nil || !strings.Contains(err.Error(), "вернули прежние настройки") {
		t.Fatalf("rollback err = %v", err)
	}
	if c := load(); c.Provider != "cloudflare" || !c.Enabled {
		t.Errorf("after rollback: %+v", c)
	}
	// Was disabled and the new server is dead — DoH turns itself off.
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare"})
	fakeChecked(t, func(string) bool { return false })
	err = SetProvider("google", "")
	if err == nil || !strings.Contains(err.Error(), "DoH выключен") {
		t.Fatalf("disable err = %v", err)
	}
	if c := load(); c.Enabled {
		t.Error("DoH must be off after a dead first choice")
	}
}

func TestSetFailoverValidation(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare"})
	if err := SetFailover(true, false, []string{"nosuch"}); err == nil {
		t.Error("an unknown chain entry must fail")
	}
	if err := SetFailover(true, false, []string{"google", "google", "cloudflare"}); err != nil {
		t.Fatalf("set: %v", err)
	}
	if c := load(); !c.Failover || len(c.Chain) != 1 || c.Chain[0] != "google" {
		t.Errorf("config = %+v", c)
	}
	if err := SetFailover(false, false, nil); err != nil {
		t.Fatalf("off: %v", err)
	}
}

func TestBootCheckIPHost(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "https://1.1.1.1/dns-query"})
	if info := BootCheck(false); info.Need {
		t.Errorf("an IP host needs no bootstrap check: %+v", info)
	}
}
