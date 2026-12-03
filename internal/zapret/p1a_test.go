package zapret

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// p1aState resets the app state like TestRouterParity does; stateful tests only run
// with a sandboxed ZM_BASE so they never touch a real installation. A placeholder
// winws.exe makes Installed() true on Windows too, and the service stays disabled
// so Restart() is a no-op there.
func p1aState(t *testing.T) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set ZM_BASE")
	}
	app.Remove(app.StateDir, app.FakeDir)
	_ = os.MkdirAll(app.StateDir, 0o755)
	resetSettings()
	_ = os.MkdirAll(filepath.Dir(WinwsExe()), 0o755)
	_ = os.WriteFile(WinwsExe(), []byte("test"), 0o644)
	app.Update(func(s *app.Settings) { s.ZapretEnabled = false })
	seedFakes(t)
}

// seedFakes lays down placeholder payloads for every fake file the
// existing tests can reference: the core supply, the Flowseal delivery set
// and the user-pickable FakeChoices (including names that are also in
// fsRefreshFakes — a Flowseal archive install refreshes them onto disk, so
// a real installation has them). The ONE name kept absent on purpose is
// tls_clienthello_www_sferum_ru.bin: it is in no delivery channel of a
// per-file install, and the p133 tests use it as the canonical missing file.
func seedFakes(t *testing.T) {
	t.Helper()
	_ = os.MkdirAll(app.FakeDir, 0o755)
	names := map[string]bool{}
	for n := range flowsealPayloadDst() {
		names[n] = true
	}
	for _, n := range []string{"stun.bin", "tls_clienthello_www_google_com.bin", "quic_initial_www_google_com.bin"} {
		names[n] = true
	}
	for _, n := range FakeChoices {
		names[n] = true
	}
	delete(names, "tls_clienthello_www_sferum_ru.bin")
	for n := range names {
		_ = os.WriteFile(filepath.Join(app.FakeDir, n), []byte("fake"), 0o644)
	}
}

func TestExtractInsertCustom(t *testing.T) {
	body := []string{
		"--filter-tcp=443", "--dpi-desync=fake", "--new",
		"#CustomStart", "--new", "--filter-tcp=8443", "--dpi-desync=fake", "--new", "#CustomEnd",
		"--new", "--filter-udp=443",
	}
	custom, rest := extractCustom(body)
	want := []string{"#CustomStart", "--filter-tcp=8443", "--dpi-desync=fake", "#CustomEnd"}
	if Join(custom) != Join(want) {
		t.Errorf("custom:\n%s\nwant:\n%s", Join(custom), Join(want))
	}
	if Join(rest) != "--filter-tcp=443\n--dpi-desync=fake\n--new\n--new\n--filter-udp=443" {
		t.Errorf("rest:\n%s", Join(rest))
	}
	out := insertCustom(rest, custom)
	if out[0] != "#CustomStart" || out[len(want)] != "--new" {
		t.Errorf("insert: block not at top:\n%s", Join(out))
	}
	// a body that already has a custom block keeps its own (router: _zc_drop guard)
	again := insertCustom(out, []string{"#CustomStart", "--filter-tcp=1", "#CustomEnd"})
	if Join(again) != Join(out) {
		t.Errorf("insert overwrote existing block:\n%s", Join(again))
	}
	// markers are case-insensitive on the router
	c2, _ := extractCustom([]string{"#customstart", "--filter-tcp=1", "#CUSTOMEND"})
	if len(c2) != 3 {
		t.Errorf("case-insensitive markers not found: %v", c2)
	}
	// no end marker — not a block
	if c3, _ := extractCustom([]string{"#CustomStart", "--filter-tcp=1"}); c3 != nil {
		t.Errorf("unterminated block extracted: %v", c3)
	}
}

func TestDohBlockAndSync(t *testing.T) {
	p1aState(t)
	blk := dohBlock()
	want := "#DoH\n--filter-tcp=443\n--hostlist-domains=cloudflare-dns.com\n" +
		"--dpi-desync=hostfakesplit\n--dpi-desync-hostfakesplit-mod=host=common.dot.dns.yandex.net\n" +
		"--dpi-desync-hostfakesplit-midhost=host-2\n--dpi-desync-split-seqovl=726\n" +
		"--dpi-desync-fooling=badsum,badseq\n--dpi-desync-badseq-increment=0"
	if Join(blk) != want {
		t.Errorf("block:\n%s\nwant:\n%s", Join(blk), want)
	}
	body := []string{"--filter-tcp=443", "--dpi-desync=fake"}
	if got := dohSync(body); Join(got) != Join(body) {
		t.Errorf("sync while off changed the body:\n%s", Join(got))
	}
	app.Update(func(s *app.Settings) { s.DohOn = true })
	got := dohSync(body)
	if got[0] != "#DoH" || got[len(blk)] != "--new" || got[len(blk)+1] != "--filter-tcp=443" {
		t.Errorf("sync while on:\n%s", Join(got))
	}
	// re-sync replaces a stale block instead of duplicating it
	stale := append([]string{"#DoH", "--filter-tcp=443", "--hostlist-domains=old.example", "--new"}, body...)
	got = dohSync(stale)
	if strings.Count(Join(got), "#DoH") != 1 || strings.Contains(Join(got), "old.example") {
		t.Errorf("re-sync:\n%s", Join(got))
	}
	if got := dohCut(got); Join(got) != Join(body) {
		t.Errorf("cut:\n%s", Join(got))
	}
}

func TestGameFakeSurvivesSetV(t *testing.T) {
	p1aState(t)
	_ = SaveBody([]string{"--filter-tcp=443"})
	if err := SetGame("1"); err != nil {
		t.Fatal(err)
	}
	if err := SetGameFake("quic_initial_5ka_ru.bin"); err != nil {
		t.Fatal(err)
	}
	if err := SetV(9); err != nil {
		t.Fatal(err)
	}
	body := Join(LoadBody())
	if !strings.Contains(body, "--dpi-desync-fake-unknown-udp="+FK+"quic_initial_5ka_ru.bin") {
		t.Errorf("game fake lost on strategy change:\n%s", body)
	}
}

func TestCustomAndDohSurviveSetV(t *testing.T) {
	p1aState(t)
	body := append([]string{}, StrategyV(7)...)
	body = append(body, "#CustomStart", "--filter-tcp=8443", "--dpi-desync=fake", "#CustomEnd")
	_ = SaveBody(body)
	if err := SetV(3); err != nil {
		t.Fatal(err)
	}
	got := LoadBody()
	if got[0] != "#CustomStart" || got[3] != "#CustomEnd" || got[4] != "--new" {
		t.Fatalf("custom block not at top after SetV:\n%s", Join(got))
	}
	if err := SetOpt("doh", "on", context.Background()); err != nil {
		t.Fatal(err)
	}
	got = LoadBody()
	if got[0] != "#CustomStart" || got[5] != "#DoH" {
		t.Fatalf("order after doh on (custom first, then #DoH):\n%s", Join(got))
	}
	if err := SetOpt("doh", "off", context.Background()); err != nil {
		t.Fatal(err)
	}
	got = LoadBody()
	if dohOn(got) {
		t.Errorf("#DoH block still present after doh off:\n%s", Join(got))
	}
	if got[0] != "#CustomStart" {
		t.Errorf("custom block lost after doh off:\n%s", Join(got))
	}
}

func TestFlowsealKeepsPayloadNames(t *testing.T) {
	bat := "--filter-udp=19294-19344,50000-50100 --dpi-desync-fake-unknown-udp=\"%BIN%tls_clienthello_4pda_to.bin\""
	out := Join(ParseFlowsealBat("general", bat))
	if !strings.Contains(out, FK+"tls_clienthello_4pda_to.bin") {
		t.Errorf("payload name rewritten:\n%s", out)
	}
	if strings.Contains(out, FK+"4pda.bin") {
		t.Errorf("payload name shortened to 4pda.bin:\n%s", out)
	}
}
