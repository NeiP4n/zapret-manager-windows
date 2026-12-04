package routing

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Package 1.3.13: bucket entries get an on/off switch — a switched-off
// entry stays in the list but gives no rule and no explanation, so the
// user no longer deletes lines just to pause them. Storage is a
// parallel off-list next to the buckets (buckets_off in routing.json).

// A pre-1.3.13 config has no buckets_off at all: loading it must leave
// every entry active (lossless migration), and a config with off
// entries must survive a JSON roundtrip unchanged.
func TestBucketsOffMigration(t *testing.T) {
	old := []byte(`{"vpn":{"enabled":true,"buckets":{"vpn":"youtube.com","direct":"2ip.io","zapret":"rutracker.org"}}}`)
	var c Config
	if err := json.Unmarshal(old, &c); err != nil {
		t.Fatal(err)
	}
	if c.VPN.BucketsOff != (VPNBuckets{}) {
		t.Fatalf("old config gained an off-list: %+v", c.VPN.BucketsOff)
	}
	if got := c.activeBuckets(); got != c.VPN.Buckets {
		t.Fatalf("migration changed the active view: %+v vs %+v", got, c.VPN.Buckets)
	}
	c.VPN.BucketsOff = VPNBuckets{Direct: "2ip.io"}
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var c2 Config
	if err := json.Unmarshal(b, &c2); err != nil {
		t.Fatal(err)
	}
	if c2.VPN.BucketsOff.Direct != "2ip.io" {
		t.Fatalf("roundtrip lost the off state: %+v", c2.VPN.BucketsOff)
	}
	if got := c2.activeBuckets(); strings.Contains(got.Direct, "2ip.io") || got.VPN != "youtube.com" {
		t.Fatalf("active view wrong after roundtrip: %+v", got)
	}
}

// The off-list is cleaned against the buckets on save: entries whose
// line is gone (deleted/edited) or duplicated drop out, survivors
// take the bucket line's own spelling.
func TestValidateBucketsOff(t *testing.T) {
	b := VPNBuckets{VPN: "YouTube.com\nopenai.com", Direct: "2ip.io"}
	off := VPNBuckets{VPN: "youtube.com\nYOUTUBE.COM\ngone.example.com", Direct: "2IP.IO", Zapret: "rutracker.org"}
	got := validateBucketsOff(b, off)
	if got.VPN != "YouTube.com" {
		t.Errorf("off.VPN = %q, want the canonical single «YouTube.com»", got.VPN)
	}
	if got.Direct != "2ip.io" {
		t.Errorf("off.Direct = %q, want «2ip.io»", got.Direct)
	}
	if got.Zapret != "" {
		t.Errorf("off.Zapret = %q, want empty (no such bucket line)", got.Zapret)
	}
}

// Generation: switched-off entries produce no rules (and a disabled
// .exe does not switch find-process-mode on); clearing the off-list
// brings every rule back.
func TestBucketsOffGenerate(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет кэши подписок")
	}
	c := vpnCfg(VPNSub{ID: "v1", Name: "Тест", Enabled: true})
	c.VPN.Buckets = VPNBuckets{
		VPN:    "youtube.com\noff.example.com",
		Direct: "example.org",
		Zapret: "rutracker.org\nspotify.exe",
	}
	c.VPN.BucketsOff = VPNBuckets{VPN: "off.example.com", Zapret: "spotify.exe"}
	if err := saveCache("v1", []ParsedNode{goodNode("NL")}); err != nil {
		t.Fatal(err)
	}
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules, _ := m["rules"].([]string)
	for _, want := range []string{"DOMAIN-SUFFIX,youtube.com,VPN", "DOMAIN-SUFFIX,example.org,DIRECT", "DOMAIN-SUFFIX,rutracker.org,DIRECT"} {
		if indexOf(rules, want) < 0 {
			t.Errorf("rule %q missing: %v", want, rules)
		}
	}
	for _, banned := range []string{"DOMAIN-SUFFIX,off.example.com,VPN", "PROCESS-NAME,spotify.exe,DIRECT"} {
		if indexOf(rules, banned) >= 0 {
			t.Errorf("switched-off entry produced rule %q", banned)
		}
	}
	if m["find-process-mode"] == "always" {
		t.Errorf("find-process-mode on although the only .exe entry is switched off")
	}
	c.VPN.BucketsOff = VPNBuckets{}
	m, err = Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules, _ = m["rules"].([]string)
	if indexOf(rules, "DOMAIN-SUFFIX,off.example.com,VPN") < 0 || indexOf(rules, "PROCESS-NAME,spotify.exe,DIRECT") < 0 {
		t.Errorf("re-enabled entries did not come back: %v", rules)
	}
	if m["find-process-mode"] != "always" {
		t.Errorf("find-process-mode = %v with a live .exe entry", m["find-process-mode"])
	}
}

// ExplainRoute mirrors generation: a switched-off entry explains
// nothing; switching it back on restores the bucket explanation.
func TestBucketsOffExplain(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: ExplainRoute читает сохранённый конфиг")
	}
	c := vpnCfg()
	c.Steer.Enabled = true // force mode "generated"
	c.VPN.Buckets = VPNBuckets{Direct: "example.org\n2ip.io"}
	c.VPN.BucketsOff = VPNBuckets{Direct: "2ip.io"}
	mu.Lock()
	_ = save(c)
	mu.Unlock()
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	if r := ExplainRoute("example.org"); !strings.Contains(r.Reason, "«Напрямую» на странице VPN") {
		t.Errorf("example.org → %q (%s), want the Direct bucket explanation", r.Route, r.Reason)
	}
	if r := ExplainRoute("2ip.io"); strings.Contains(r.Reason, "«Напрямую» на странице VPN") {
		t.Errorf("2ip.io explained by a switched-off entry: %q (%s)", r.Route, r.Reason)
	}
	c.VPN.BucketsOff = VPNBuckets{}
	mu.Lock()
	_ = save(c)
	mu.Unlock()
	if r := ExplainRoute("2ip.io"); !strings.Contains(r.Reason, "«Напрямую» на странице VPN") {
		t.Errorf("2ip.io back on → %q (%s), want the Direct bucket explanation", r.Route, r.Reason)
	}
}

// The off state persists through the routing KV (save → Load).
func TestBucketsOffSaveLoad(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет routing.json")
	}
	c := vpnCfg()
	c.VPN.Buckets = VPNBuckets{VPN: "youtube.com", Direct: "2ip.io"}
	c.VPN.BucketsOff = VPNBuckets{Direct: "2ip.io"}
	mu.Lock()
	err := save(c)
	mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	got := Load()
	if got.VPN.BucketsOff.Direct != "2ip.io" || got.VPN.Buckets.Direct != "2ip.io" {
		t.Fatalf("off state lost in save/load: buckets=%+v off=%+v", got.VPN.Buckets, got.VPN.BucketsOff)
	}
}

// Backup roundtrip: routing.json rides inside every .zmb (state/…),
// so a backup taken with off entries must restore them verbatim.
func TestBucketsOffBackupRoundtrip(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет routing.json и бэкап")
	}
	c := vpnCfg()
	c.VPN.Buckets = VPNBuckets{Direct: "2ip.io\nexample.org"}
	c.VPN.BucketsOff = VPNBuckets{Direct: "2ip.io"}
	mu.Lock()
	if err := save(c); err != nil {
		mu.Unlock()
		t.Fatal(err)
	}
	mu.Unlock()
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	info, err := app.CreateBackup("p1313-test", false, "тест тумблеров корзин")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.DeleteBackup(info.File) }()
	bk, err := app.ReadStoredBackup(info.File)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range bk.Files() {
		if f == "state/routing.json" {
			found = true
		}
	}
	if !found {
		t.Fatalf("routing.json не попал в бэкап: %v", bk.Files())
	}
	// Wipe the live config, restore from the backup, expect the
	// off state back exactly as saved.
	mu.Lock()
	_ = save(Config{})
	mu.Unlock()
	if got := Load(); got.VPN.BucketsOff.Direct != "" {
		t.Fatalf("предусловие не выполнено: конфиг не очистился (%+v)", got.VPN.BucketsOff)
	}
	if err := bk.Apply(); err != nil {
		t.Fatal(err)
	}
	got := Load()
	if got.VPN.Buckets.Direct != "2ip.io\nexample.org" || got.VPN.BucketsOff.Direct != "2ip.io" {
		t.Fatalf("бэкап не вернул состояние корзин: buckets=%+v off=%+v", got.VPN.Buckets, got.VPN.BucketsOff)
	}
}
