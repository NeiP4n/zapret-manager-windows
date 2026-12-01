package routing

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
)

func TestParseListsJSON(t *testing.T) {
	arr := `[
		{"name": "Видео", "url": "https://x.test/video.lst", "subnets": "https://x.test/video-ip.lst"},
		{"id": "games", "title": "Игры", "link": "https://x.test/games.lst"},
		{"name": "Видео", "url": "https://x.test/video2.lst"},
		{"name": "", "url": "https://x.test/noname.lst"},
		{"name": "Без ссылки"}
	]`
	items, err := parseListsJSON([]byte(arr), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("want 2 items, got %d: %+v", len(items), items)
	}
	if items[0].ID != "u_c1_"+"видео" && !strings.HasPrefix(items[0].ID, "u_c1_") {
		t.Fatalf("unexpected id %q", items[0].ID)
	}
	if items[0].Subnets != "https://x.test/video-ip.lst" {
		t.Fatalf("subnets alias lost: %+v", items[0])
	}
	if items[1].ID != "u_c1_games" || items[1].Domains != "https://x.test/games.lst" {
		t.Fatalf("link alias wrong: %+v", items[1])
	}

	obj := `{"lists": [{"name": "Новости", "domains": "https://t.test/n.lst", "ip": "https://t.test/n-ip.lst"}]}`
	items, err = parseListsJSON([]byte(obj), TachyonCatalogID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || !strings.HasPrefix(items[0].ID, "tach_") || items[0].Subnets != "https://t.test/n-ip.lst" {
		t.Fatalf("object form wrong: %+v", items)
	}

	if _, err := parseListsJSON([]byte(`{"lists": []}`), "c1"); err == nil {
		t.Fatal("empty catalog must error")
	}
	if _, err := parseListsJSON([]byte(`not json`), "c1"); err == nil {
		t.Fatal("garbage must error")
	}
}

func TestCatalogServiceResolution(t *testing.T) {
	if err := saveCatalogItems([]ListItem{{ID: "u_c1_news", Title: "Мои новости", Domains: "https://x.test/n.lst", Source: "c1"}}); err != nil {
		t.Fatal(err)
	}
	defer saveCatalogItems(nil)
	s, ok := serviceByID("u_c1_news")
	if !ok || s.Domains != "https://x.test/n.lst" {
		t.Fatalf("catalog service not resolved: %+v ok=%v", s, ok)
	}
	found := false
	for _, sv := range allServices() {
		if sv.ID == "u_c1_news" {
			found = true
		}
		if sv.ID == "youtube" && sv.Source != "itdoginfo" {
			t.Fatalf("built-in source = %q", sv.Source)
		}
	}
	if !found {
		t.Fatal("allServices misses catalog entries")
	}
	if _, ok := serviceByID("youtube"); !ok {
		t.Fatal("built-in service lost")
	}
}

func genJSON(t *testing.T, c Config) string {
	t.Helper()
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func TestChainGenerate(t *testing.T) {
	base := []Section{
		{ID: "s1", Name: "VPN", Enabled: true, Mode: "links", Links: "ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#NL-1"},
		{ID: "s2", Name: "Sub", Enabled: true, Mode: "subscription", SubURLs: "https://example.com/sub", Chain: "s1"},
	}
	out := genJSON(t, Config{Sections: base})
	if !strings.Contains(out, `"dialer-proxy":"VPN"`) {
		t.Fatalf("chain override missing:\n%s", out)
	}
	// cycle: both chains dropped, config still generated
	cyc := []Section{
		{ID: "s1", Name: "A", Enabled: true, Mode: "links", Links: "ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#NL-1", Chain: "s2"},
		{ID: "s2", Name: "B", Enabled: true, Mode: "subscription", SubURLs: "https://example.com/sub", Chain: "s1"},
	}
	out = genJSON(t, Config{Sections: cyc})
	if strings.Contains(out, "dialer-proxy") {
		t.Fatalf("cycle chain must be dropped:\n%s", out)
	}
	// chain to a disabled section: dropped
	dis := []Section{
		{ID: "s1", Name: "A", Enabled: false, Mode: "links", Links: "ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#NL-1"},
		{ID: "s2", Name: "B", Enabled: true, Mode: "subscription", SubURLs: "https://example.com/sub", Chain: "s1"},
	}
	out = genJSON(t, Config{Sections: dis})
	if strings.Contains(out, "dialer-proxy") {
		t.Fatalf("chain to disabled section must be dropped:\n%s", out)
	}
}

func TestAutoExcludeGenerate(t *testing.T) {
	c := Config{Sections: []Section{
		{ID: "s1", Name: "VPN", Enabled: true, Mode: "links", Links: "ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#NL-1", AutoExclude: "Premium, Trial"},
	}}
	out := genJSON(t, c)
	if !strings.Contains(out, `"exclude-filter":"(?i)Premium|Trial"`) {
		t.Fatalf("auto exclude-filter missing:\n%s", out)
	}
}

func TestValidateChain(t *testing.T) {
	c := Config{Sections: []Section{
		{ID: "s1", Name: "A", Mode: "links"},
		{ID: "s2", Name: "B", Mode: "subscription", Chain: "s1"},
		{ID: "s3", Name: "W", Mode: "warp"},
	}}
	if err := validateChain(c, Section{ID: "s2", Name: "B", Mode: "subscription", Chain: "s1"}); err != nil {
		t.Fatalf("valid chain rejected: %v", err)
	}
	if err := validateChain(c, Section{ID: "s1", Name: "A", Mode: "links", Chain: "s1"}); err == nil {
		t.Fatal("self chain must error")
	}
	if err := validateChain(c, Section{ID: "s1", Name: "A", Mode: "links", Chain: "nope"}); err == nil {
		t.Fatal("missing target must error")
	}
	if err := validateChain(c, Section{ID: "s3", Name: "W", Mode: "warp", Chain: "s1"}); err == nil {
		t.Fatal("warp section must not chain")
	}
	cyc := Config{Sections: []Section{
		{ID: "s1", Name: "A", Mode: "links", Chain: "s2"},
		{ID: "s2", Name: "B", Mode: "subscription", Chain: "s1"},
	}}
	if err := validateChain(cyc, Section{ID: "s1", Name: "A", Mode: "links", Chain: "s2"}); err == nil {
		t.Fatal("cycle must error")
	}
	if err := validateChain(c, Section{ID: "s1", Name: "A", Mode: "links", Chain: "warp"}); err != nil {
		t.Fatalf("chain to warp must pass: %v", err)
	}
}

func TestNightDue(t *testing.T) {
	loc := time.Local
	at := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, loc) }
	yesterday := at(1, 12, 0).Unix()
	tonightDone := at(2, 3, 10).Unix()
	cases := []struct {
		name string
		c    Config
		now  time.Time
		want bool
	}{
		{"before window", Config{ListsAt: yesterday}, at(2, 2, 59), false},
		{"in window, stale", Config{ListsAt: yesterday}, at(2, 3, 30), true},
		{"in window, done tonight", Config{ListsAt: tonightDone}, at(2, 4, 0), false},
		{"after window", Config{ListsAt: yesterday}, at(2, 5, 0), false},
		{"midday", Config{ListsAt: yesterday}, at(2, 12, 0), false},
	}
	for _, tc := range cases {
		if got := nightDue(tc.c, tc.now); got != tc.want {
			t.Errorf("%s: nightDue = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestProviderSection(t *testing.T) {
	cases := map[string]string{
		"sub":          "mixomo",
		"s1-sub0":      "s1",
		"sec9-sub12":   "sec9",
		"s1-links":     "s1",
		"s1-sub0-prev": "",
		"WARP":         "",
	}
	for in, want := range cases {
		if got := providerSection(in); got != want {
			t.Errorf("providerSection(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestGenerateValidP10 is TestGenerateValid plus the П10 constructs: an exit
// chain through another section and through WARP, «Убрать из Авто» and a
// catalog («Мои списки») service — validated by the real mihomo binary.
func TestGenerateValidP10(t *testing.T) {
	bin := os.Getenv("ZM_MIHOMO")
	if bin == "" {
		t.Skip("ZM_MIHOMO")
	}
	_ = os.MkdirAll(rulesDir(), 0o755)
	if err := saveCatalogItems([]ListItem{{ID: "u_c1_news", Title: "Мои новости", Domains: "https://x.test/n.lst", Source: "c1"}}); err != nil {
		t.Fatal(err)
	}
	defer saveCatalogItems(nil)
	_ = app.WriteText(listFile("u_c1_news"), "+.example-news.com\n")
	ws := []warpAcc{{Keys: awg.Keys{Priv: "aGVsbG8tdGhpcy1pcy1hLWR1bW15LXRlc3Qta2V5IT0=", Peer: "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=", V4: "172.16.0.2", V6: "2606:4700:110:85f2::1"}, Endpoint: "162.159.192.1:2408"}}
	b, _ := json.Marshal(ws)
	_ = app.WriteFileAtomic(warpKeysPath(), b)
	c := Load()
	c.Sections = []Section{
		{ID: "s1", Name: "VPN", Enabled: true, Mode: "links", Links: "ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#NL-Premium\nss://YWVzLTI1Ni1nY206cGFzcw@5.6.7.8:8388#NL-2", Services: []string{"u_c1_news"}, AutoExclude: "Premium"},
		{ID: "s2", Name: "Sub", Enabled: true, Mode: "subscription", SubURLs: "https://example.com/sub", Chain: "s1"},
		{ID: "s3", Name: "ViaWarp", Enabled: true, Mode: "links", Links: "ss://YWVzLTI1Ni1nY206cGFzcw@9.9.9.9:8388#DE-1", Chain: "warp"},
	}
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.MarshalIndent(m, "", " ")
	if !strings.Contains(string(out), `"dialer-proxy": "VPN"`) || !strings.Contains(string(out), `"dialer-proxy": "WARP"`) {
		t.Fatalf("chains missing in generated config:\n%s", out)
	}
	p := filepath.Join(Dir(), "test10.json")
	_ = os.WriteFile(p, out, 0o644)
	res, err := exec.Command(bin, "-t", "-d", Dir(), "-f", p).CombinedOutput()
	t.Logf("%s", res)
	if err != nil {
		t.Fatalf("mihomo -t failed on П10 config: %v", err)
	}
}
