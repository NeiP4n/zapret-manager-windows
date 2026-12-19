package zapret

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------------- П3: scoring / threshold ----------------

func TestAutoNeed(t *testing.T) {
	for _, c := range []struct{ total, want int }{
		{0, 2}, {10, 2}, {33, 2}, {39, 2}, {40, 2}, {59, 2}, {60, 3}, {100, 5}, {200, 10},
	} {
		if got := autoNeed(c.total); got != c.want {
			t.Errorf("autoNeed(%d) = %d, want %d", c.total, got, c.want)
		}
	}
}

func TestWorstOf(t *testing.T) {
	if worstOf(30, 28, 35) != 28 || worstOf(5, 5, 5) != 5 || worstOf(0, 10, 10) != 0 {
		t.Fatal("worstOf broken")
	}
}

// ---------------- П3: failure classification / verdict ----------------

func TestClassifyFail(t *testing.T) {
	dns := &net.DNSError{IsNotFound: true, Name: "example.com"}
	if got := classifyFail(dns); got != "dns" {
		t.Errorf("dns: %s", got)
	}
	if got := classifyFail(fmt.Errorf("Get: %w", dns)); got != "dns" {
		t.Errorf("wrapped dns: %s", got)
	}
	dial := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	if got := classifyFail(dial); got != "ip" {
		t.Errorf("dial: %s", got)
	}
	read := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset by peer")}
	if got := classifyFail(read); got != "dpi" {
		t.Errorf("read: %s", got)
	}
	if got := classifyFail(errors.New("tls handshake timeout")); got != "dpi" {
		t.Errorf("tls: %s", got)
	}
}

func TestIpdnsVerdict(t *testing.T) {
	w := func(hosts ...string) map[string]string {
		m := map[string]string{}
		for _, h := range hosts {
			m[h] = "ip"
		}
		return m
	}
	if !ipdnsVerdict(w("a", "b"), 3) {
		t.Error("2 of 3 must be a verdict")
	}
	if !ipdnsVerdict(w("a", "b", "c"), 6) {
		t.Error("3 of 6 must be a verdict")
	}
	if ipdnsVerdict(w("a"), 2) {
		t.Error("a single ip fail is not a verdict")
	}
	if ipdnsVerdict(w("a", "b"), 5) {
		t.Error("2 of 5 is not dominated")
	}
	if ipdnsVerdict(nil, 0) {
		t.Error("no fails — no verdict")
	}
}

// ---------------- П3: addons parsing / keys ----------------

func TestParseTestExtraShapes(t *testing.T) {
	x, err := ParseTestExtra("youtube", "ipid")
	if err != nil || !x.Ipid || x.Gv != 0 || x.GvAll {
		t.Fatalf("ipid: %+v %v", x, err)
	}
	x, err = ParseTestExtra("custom_yt", "ipid,gvall")
	if err != nil || !x.Ipid || !x.GvAll {
		t.Fatalf("ipid,gvall: %+v %v", x, err)
	}
	if _, err = ParseTestExtra("youtube", "gvall gv3"); err == nil {
		t.Error("gvall + gvN must be an error (one gVideo choice)")
	}
	if _, err = ParseTestExtra("youtube", "foo"); err == nil {
		t.Error("unknown token must be an error")
	}
	if _, err = ParseTestExtra("v", "ipid"); err == nil {
		t.Error("addons on a plain mode must be an error")
	}
	if x, err = ParseTestExtra("v", "-"); err != nil || x.Ipid || x.Gv != 0 {
		t.Errorf("dash: %+v %v", x, err)
	}
	if x, err = ParseTestExtra("gvonly", ""); err != nil || x.Base != "none" || x.Ipid {
		t.Errorf("gvonly empty: %+v %v", x, err)
	}
	if x, err = ParseTestExtra("gvonly", "none ipid"); err != nil || x.Base != "none" || x.Ipid {
		t.Errorf("gvonly none+ipid (ipid forced off): %+v %v", x, err)
	}
	if _, err = ParseTestExtra("gvonly", "ipid"); err == nil {
		t.Error("gvonly ipid without a base must be an error")
	}
}

func TestTestKeyRoundTrip(t *testing.T) {
	for _, c := range []struct {
		key  string
		base string
		x    testExtra
	}{
		{"youtube", "youtube", testExtra{}},
		{"youtube_ipid", "youtube", testExtra{Ipid: true}},
		{"youtube_gv5", "youtube", testExtra{Gv: 5}},
		{"custom_yt_ipid_gv12", "custom_yt", testExtra{Ipid: true, Gv: 12}},
		{"gvonly", "gvonly", testExtra{}},
		{"v_flowseal", "v_flowseal", testExtra{}},
	} {
		if got := testKey(c.base, c.x); got != c.key {
			t.Errorf("testKey(%s, %+v) = %s, want %s", c.base, c.x, got, c.key)
		}
		base, x, ok := parseTestKey(c.key)
		if !ok || base != c.base || x != c.x {
			t.Errorf("parseTestKey(%s) = %s %+v %v", c.key, base, x, ok)
		}
		if !TestKeyOK(c.key) {
			t.Errorf("TestKeyOK(%s) = false", c.key)
		}
	}
	if TestKeyOK("bogus") || TestKeyOK("youtube_foo") {
		t.Error("bogus keys must not parse")
	}
}

// seedYoutube writes a two-strategy StrYoutube fixture (Yv05 carries a native
// --ip-id=zero, like several stock strategies do).
func seedYoutube(t *testing.T) {
	t.Helper()
	lines := []string{
		"#Yv03",
		"--filter-tcp=443",
		"--hostlist=" + GoogleList,
		"--dpi-desync=hostfakesplit",
		"--dpi-desync-fooling=badseq",
		"#Yv05",
		"--filter-tcp=443",
		"--hostlist=" + GoogleList,
		"--ip-id=zero",
		"--dpi-desync=fake",
	}
	if err := app.WriteText(youtubeFile(), Join(lines)+"\n"); err != nil {
		t.Fatal(err)
	}
}

func TestParseTestExtraSemantic(t *testing.T) {
	p1aState(t)
	seedGVideo(t) // gVideo1, gVideo3
	seedYoutube(t)
	if x, err := ParseTestExtra("youtube", "gv1"); err != nil || x.Gv != 1 {
		t.Errorf("gv1: %+v %v", x, err)
	}
	if _, err := ParseTestExtra("youtube", "gv2"); err == nil {
		t.Error("gv2 is not in the list — must be an error")
	}
	if x, err := ParseTestExtra("gvonly", "Yv03 ipid"); err != nil || x.Base != "Yv03" || !x.Ipid {
		t.Errorf("gvonly Yv03 ipid: %+v %v", x, err)
	}
	if _, err := ParseTestExtra("gvonly", "Yv99"); err == nil {
		t.Error("Yv99 is not in the list — must be an error")
	}
	// TestKeys enumerates the addon keys for the seeded gVideo list.
	keys := strings.Join(TestKeys(), " ")
	for _, want := range []string{"youtube_gv1", "youtube_ipid_gv3", "custom_yt_gv3", "gvonly"} {
		if !strings.Contains(keys, want) {
			t.Errorf("TestKeys missing %s: %s", want, keys)
		}
	}
}

func TestResolveExtraDefault(t *testing.T) {
	p1aState(t)
	app.Update(func(s *app.Settings) { s.Ipid, s.GVideo = "on", 3 })
	x, err := resolveExtra("youtube", "")
	if err != nil || !x.Ipid || x.Gv != 3 {
		t.Errorf("default pick: %+v %v", x, err)
	}
	x, err = resolveExtra("youtube", "-")
	if err != nil || x.Ipid || x.Gv != 0 {
		t.Errorf("dash pick: %+v %v", x, err)
	}
	x, err = resolveExtra("v", "")
	if err != nil || x.Ipid || x.Gv != 0 {
		t.Errorf("plain mode: %+v %v", x, err)
	}
}

// ---------------- П3: ipid wraps ----------------

func TestIpidTestWrap(t *testing.T) {
	in := []string{
		"#Yv03",
		"--filter-tcp=443",
		"--hostlist=" + GoogleList,
		"--dpi-desync=fake",
		"--new",
		"--filter-udp=443",
		"--dpi-desync=fake",
	}
	out := ipidTestWrap(in)
	want := []string{
		"#Yv03",
		"--filter-tcp=443",
		"--hostlist=" + GoogleList,
		"--dpi-desync=fake",
		"--ip-id=zero",
		"--new",
		"--filter-udp=443",
		"--dpi-desync=fake",
	}
	if Join(out) != Join(want) {
		t.Fatalf("wrap:\n%s\nwant:\n%s", Join(out), Join(want))
	}
	// a profile that already carries an --ip-id= variant stays untouched
	in2 := []string{"--filter-tcp=443", "--ip-id=foo", "--dpi-desync=fake"}
	if Join(ipidTestWrap(in2)) != Join(in2) {
		t.Error("existing --ip-id must block the wrap")
	}
}

func ipidFixtureBody() []string {
	return []string{
		"#Yv03",
		"--filter-tcp=443",
		"--hostlist=" + GoogleList,
		"--dpi-desync=fake",
		"--new",
		"#Yv05",
		"--filter-tcp=443",
		"--hostlist=" + GoogleList,
		"--ip-id=zero",
		"--dpi-desync=fake",
		"--new",
		"--filter-tcp=80",
		"--hostlist=lists/other.txt",
		"--ip-id=zero",
	}
}

func TestIpidApply(t *testing.T) {
	body := ipidFixtureBody()
	on := ipidApply(body, "on")
	// Yv03: zero inserted right after the hostlist line
	if on[3] != "--ip-id=zero" {
		t.Errorf("on: line 3 = %q, want --ip-id=zero\n%s", on[3], Join(on))
	}
	// Yv05 already masked in the right place — its block survives unchanged
	if !strings.Contains(Join(on), Join(body[5:10])) {
		t.Errorf("on: Yv05 changed:\n%s", Join(on))
	}
	// the non-YouTube profile keeps its own --ip-id=zero untouched
	if on[len(on)-1] != "--ip-id=zero" {
		t.Errorf("on: other profile touched:\n%s", Join(on))
	}
	// on is idempotent
	if Join(ipidApply(on, "on")) != Join(on) {
		t.Error("on must be idempotent")
	}
	off := ipidApply(body, "off")
	// Yv05's zero is stripped, the other profile's zero stays
	if strings.Contains(Join(off[5:9]), "--ip-id=zero") {
		t.Errorf("off: Yv05 still masked:\n%s", Join(off))
	}
	if off[len(off)-1] != "--ip-id=zero" {
		t.Errorf("off: other profile touched:\n%s", Join(off))
	}
	if !ipidOn(body) || ipidOn(off) {
		t.Error("ipidOn scan broken")
	}
	// a foreign --ip-id variant in the YouTube profile is replaced by zero on "on"
	b2 := ipidFixtureBody()
	b2[3] = "--ip-id=foo"
	on2 := ipidApply(b2, "on")
	if strings.Contains(Join(on2), "--ip-id=foo") || on2[3] != "--ip-id=zero" {
		t.Errorf("on replace:\n%s", Join(on2))
	}
}

func TestIpidSyncTriState(t *testing.T) {
	p1aState(t)
	body := ipidFixtureBody()
	// unset: the body is never touched — native --ip-id=zero survives
	if Join(ipidSync(body)) != Join(body) {
		t.Error("unset ipid must leave the body byte-identical")
	}
	app.Update(func(s *app.Settings) { s.Ipid = "off" })
	if Join(ipidSync(body)) != Join(ipidApply(body, "off")) {
		t.Error("off sync mismatch")
	}
	app.Update(func(s *app.Settings) { s.Ipid = "on" })
	if Join(ipidSync(body)) != Join(ipidApply(body, "on")) {
		t.Error("on sync mismatch")
	}
}

// ---------------- П3: candidates with addons ----------------

func TestCandidatesAddons(t *testing.T) {
	p1aState(t)
	seedGVideo(t)
	seedYoutube(t)
	ctx := context.Background()

	blocks, err := candidates(ctx, "youtube", testExtra{Ipid: true, Gv: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 2 {
		t.Fatalf("candidates: %d", len(blocks))
	}
	for _, b := range blocks {
		if b.Lines[0] != "#gvideo1" {
			t.Errorf("%s: gv block not prepended: %q", b.Name, b.Lines[0])
		}
	}
	// Yv03 had no ip-id: the wrap appends it at the end of its profile
	yv03 := Join(blocks[0].Lines)
	if !strings.Contains(yv03, "--dpi-desync-fooling=badseq\n--ip-id=zero") {
		t.Errorf("Yv03 wrap:\n%s", yv03)
	}

	// gvonly over a base: "без gVideo" first, then one candidate per variant
	blocks, err = candidates(ctx, "gvonly", testExtra{Base: "Yv03"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 3 || blocks[0].Name != "без gVideo" || blocks[1].Name != "gVideo1" || blocks[2].Name != "gVideo3" {
		var names []string
		for _, b := range blocks {
			names = append(names, b.Name)
		}
		t.Fatalf("gvonly candidates: %v", names)
	}
	if blocks[1].Lines[0] != "#gvideo1" || !strings.Contains(Join(blocks[1].Lines), "--hostlist="+GoogleList) {
		t.Errorf("gvonly wrapped candidate:\n%s", Join(blocks[1].Lines))
	}
	// gvonly without a base: bare gVideo blocks, as before
	blocks, err = candidates(ctx, "gvonly", testExtra{Base: "none"}, nil)
	if err != nil || len(blocks) != 2 || blocks[0].Name != "gVideo1" {
		t.Errorf("gvonly none: %v %v", blocks, err)
	}
}

// ---------------- П3: TestApply ----------------

func TestTestApply(t *testing.T) {
	p1aState(t)
	seedGVideo(t)
	seedYoutube(t)

	if _, err := TestApply("v_flowseal", "v3"); err == nil || !strings.Contains(err.Error(), "обычным способом") {
		t.Errorf("plain mode apply: %v", err)
	}
	if _, err := TestApply("bogus", "Yv03"); err == nil {
		t.Error("bogus key must be an error")
	}
	if _, err := TestApply("youtube_gv2", "Yv03"); err == nil {
		t.Error("gVideo2 is gone — must be an error")
	}
	if _, err := TestApply("youtube", "Yv99"); err == nil {
		t.Error("Yv99 is gone — must be an error")
	}
	// failed applies must not touch the standing selections
	if s := app.S(); s.Ipid != "" || s.GVideo != 0 {
		t.Fatalf("selections changed by failed applies: %+v", s)
	}

	// youtube + ipid: the masking becomes standing and lands in the body
	extra, err := TestApply("youtube_ipid", "Yv03")
	if err != nil {
		t.Fatal(err)
	}
	if extra != "ipid" {
		t.Errorf("extra label: %q", extra)
	}
	if s := app.S(); s.Ipid != "on" || s.GVideo != 0 {
		t.Fatalf("selections after ipid apply: %+v", s)
	}
	body := Join(LoadBody())
	if !strings.Contains(body, "--hostlist="+GoogleList+"\n--ip-id=zero") {
		t.Errorf("ipid not applied to the body:\n%s", body)
	}

	// youtube + gv1, no ipid in the key: standing ipid is cleared to unset, so
	// Yv05's native --ip-id=zero survives; the #gvideo1 block appears
	if _, err := TestApply("youtube_gv1", "Yv05"); err != nil {
		t.Fatal(err)
	}
	if s := app.S(); s.Ipid != "" || s.GVideo != 1 {
		t.Fatalf("selections after gv apply: %+v", s)
	}
	body = Join(LoadBody())
	if !strings.Contains(body, "#gvideo1") {
		t.Errorf("gvideo block missing:\n%s", body)
	}
	if !strings.Contains(body, "--ip-id=zero") {
		t.Errorf("native --ip-id=zero of Yv05 must survive an unset ipid:\n%s", body)
	}
	st := GetStatus()
	if st.Gv != "1" || st.IpidWant != "" || !st.Ipid {
		t.Errorf("status after applies: gv=%q ipid_want=%q ipid=%v", st.Gv, st.IpidWant, st.Ipid)
	}
}

func TestTestApplyCustomYt(t *testing.T) {
	p1aState(t)
	seedGVideo(t)
	custom := "#myyt\n--filter-tcp=443\n--hostlist=" + GoogleList + "\n--dpi-desync=fake\n"
	if _, err := SetCustomTest(custom); err != nil {
		t.Fatal(err)
	}
	if _, err := TestApply("custom_yt_ipid", "gone"); err == nil {
		t.Error("a vanished custom strategy must be an error")
	}
	if _, err := TestApply("custom_yt_ipid", "myyt"); err != nil {
		t.Fatal(err)
	}
	if s := app.S(); s.Ipid != "on" {
		t.Fatalf("ipid selection: %+v", s)
	}
	body := Join(LoadBody())
	// the textual wrap appends --ip-id=zero, then the standing ipid sync (the
	// selection was set before the apply, as in the router's test_apply)
	// normalizes it to right after the hostlist line
	if !strings.Contains(body, "--hostlist="+GoogleList+"\n--ip-id=zero") {
		t.Errorf("custom block not ipid-applied:\n%s", body)
	}
}

// ---------------- П3: autobest journal ----------------

func TestAutoJournal(t *testing.T) {
	p1aState(t)
	for i := 1; i <= autoLogMax+2; i++ {
		pushAutoLog(AutoLast{At: int64(i), Mode: "v", Best: fmt.Sprintf("v%d", i), Result: "kept"})
	}
	log := AutoLogGet()
	if len(log) != autoLogMax {
		t.Fatalf("journal depth: %d", len(log))
	}
	if log[0].Best != fmt.Sprintf("v%d", autoLogMax+2) || log[autoLogMax-1].Best != "v3" {
		t.Errorf("journal order: %s … %s", log[0].Best, log[autoLogMax-1].Best)
	}
	AutoLastClear()
	if len(AutoLogGet()) != 0 {
		t.Error("clear must empty the journal")
	}
}
