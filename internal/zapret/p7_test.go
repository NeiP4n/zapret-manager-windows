package zapret

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------------- П7: strategy2 list editor round-trip ----------------

func TestZ2BodyRoundTrip(t *testing.T) {
	bodies := []string{
		strings.Join(default2Opt, "\n") + "\n",
		"# Мои стратегии\n\n--filter-tcp=443 --lua-desync=fake:blob=fake_default_tls --new\n#--filter-udp=443 --lua-desync=fake:blob=fake_default_quic\n",
		"--filter-tcp=80\n--payload=http_req\n--lua-desync=multisplit:pos=2 --new\n--filter-tcp=443 --lua-desync=fake:blob=blob_stun\n# хвостовой комментарий\n",
		"--lua-desync=fake:blob=blob_stun\n",
	}
	for i, b := range bodies {
		if got := serialize2Body(parse2Body(b)); got != b {
			t.Errorf("body %d round-trip:\n%q\nwant:\n%q", i, got, b)
		}
	}
}

func TestZ2ProfileToggleBytes(t *testing.T) {
	body := "--filter-tcp=443 --lua-desync=fake:blob=fake_default_tls --new\n--filter-udp=443 --lua-desync=fake:blob=fake_default_quic\n"
	if n := len(profiles2(parse2Body(body))); n != 2 {
		t.Fatalf("profiles: %d", n)
	}
	items := parse2Body(body)
	profiles2(items)[1].setOn(false)
	got := serialize2Body(items)
	want := "--filter-tcp=443 --lua-desync=fake:blob=fake_default_tls --new\n#--filter-udp=443 --lua-desync=fake:blob=fake_default_quic\n"
	if got != want {
		t.Errorf("disabled:\n%q\nwant:\n%q", got, want)
	}
	// re-enabling restores the exact bytes
	items2 := parse2Body(got)
	profiles2(items2)[1].setOn(true)
	if got2 := serialize2Body(items2); got2 != body {
		t.Errorf("re-enabled:\n%q\nwant:\n%q", got2, body)
	}
	// a hand comment inside the body is never uncommented
	b2 := "# примечание\n--filter-tcp=443 --lua-desync=fake:blob=blob_stun\n"
	it := parse2Body(b2)
	profiles2(it)[0].setOn(false)
	profiles2(it)[0].setOn(true)
	if got := serialize2Body(it); got != b2 {
		t.Errorf("comment safety:\n%q\nwant:\n%q", got, b2)
	}
}

func p7State(t *testing.T) {
	t.Helper()
	p1aState(t)
	_ = os.MkdirAll(app.BinZapret2, 0o755)
	_ = os.WriteFile(Winws2Exe(), []byte("test"), 0o644)
	_ = os.MkdirAll(app.FakeDir, 0o755)
	// blob_stun resolves to stun.bin; blobHave requires a non-empty file
	// and checkBlobs2 downloads only what is missing — delete the p1a
	// seed's placeholder so the stubbed fetch is what lands it.
	_ = os.Remove(filepath.Join(app.FakeDir, "stun.bin"))
}

func TestZ2ListSetAndGet(t *testing.T) {
	p7State(t)
	body := "--filter-tcp=80 --lua-desync=fake:blob=fake_default_http --new\n--filter-tcp=443 --lua-desync=fake:blob=fake_default_tls --new\n--filter-udp=443 --lua-desync=fake:blob=fake_default_quic\n"
	if err := app.WriteText(body2Path(), body); err != nil {
		t.Fatal(err)
	}
	li := List2Get()
	if li.Total != 3 || li.Enabled != 3 {
		t.Fatalf("list: total=%d enabled=%d", li.Total, li.Enabled)
	}
	// swap the first two, disable the third — through the API surface
	items := []Z2ProfInfo{{I: 1, On: true}, {I: 0, On: true}, {I: 2, On: false}}
	if err := List2Set(items); err != nil {
		t.Fatal(err)
	}
	want := "--filter-tcp=443 --lua-desync=fake:blob=fake_default_tls --new\n--filter-tcp=80 --lua-desync=fake:blob=fake_default_http --new\n#--filter-udp=443 --lua-desync=fake:blob=fake_default_quic\n"
	if got := Opt2Get(); got != want {
		t.Errorf("after set:\n%q\nwant:\n%q", got, want)
	}
	// a no-op save reproduces the file byte for byte
	li = List2Get()
	noop := make([]Z2ProfInfo, 0, li.Total)
	for _, it := range li.Items {
		noop = append(noop, Z2ProfInfo{I: it.I, On: it.On})
	}
	if err := List2Set(noop); err != nil {
		t.Fatal(err)
	}
	if got := Opt2Get(); got != want {
		t.Errorf("no-op save changed the body:\n%q", got)
	}
	// a stale list is rejected
	if err := List2Set([]Z2ProfInfo{{I: 0, On: true}}); err == nil {
		t.Error("short list must be rejected")
	}
	if err := List2Set([]Z2ProfInfo{{I: 0, On: true}, {I: 0, On: true}, {I: 1, On: true}}); err == nil {
		t.Error("duplicated index must be rejected")
	}
	// rollback returns the pre-edit body
	if err := Config2Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := Opt2Get(); got != want {
		t.Errorf("after rollback:\n%q\nwant the pre-noop state %q", got, want)
	}
}

// ---------------- П7: ports2 sync (П4 remainder) ----------------

func TestZ2ScanLuaDesync(t *testing.T) {
	tcp, udp, wt, wu := scanBodyPorts([]string{"--filter-tcp=443", "--lua-desync=fake:blob=blob_stun", "--new", "--filter-udp=443", "--lua-desync=fake"})
	if tcp != "443" || udp != "443" || wt || wu {
		t.Errorf("lua scan: %q %q %v %v", tcp, udp, wt, wu)
	}
	// a lua-desync profile without filters wildcards both protocols
	_, _, wt, wu = scanBodyPorts([]string{"--lua-desync=fake:blob=blob_stun"})
	if !wt || !wu {
		t.Errorf("lua wildcard: %v %v", wt, wu)
	}
}

func TestSyncPorts2(t *testing.T) {
	p7State(t)
	body := "--filter-tcp=443,8443 --lua-desync=fake:blob=blob_stun --new\n--filter-udp=443 --lua-desync=fake:blob=fake_default_quic\n"
	if err := app.WriteText(body2Path(), body); err != nil {
		t.Fatal(err)
	}
	if !SyncPorts2() {
		t.Fatal("first sync must report a change")
	}
	p := loadPorts2()
	if p.TCP != "80,443,8443" || p.UDP != "443" {
		t.Errorf("synced ports: %+v", p)
	}
	if !p.OwnSet {
		t.Error("own ports must be captured")
	}
	// the user's own port survives a strategy change
	if _, err := SetPorts2("sync", "9000", ""); err != nil {
		t.Fatal(err)
	}
	body2 := "--filter-tcp=443 --lua-desync=fake:blob=blob_stun\n"
	if err := app.WriteText(body2Path(), body2); err != nil {
		t.Fatal(err)
	}
	SyncPorts2()
	p = loadPorts2()
	if p.TCP != "443,9000" {
		t.Errorf("own port lost: %+v", p)
	}
	// manual mode is left alone by the sync
	if _, err := SetPorts2("manual", "8080", "53"); err != nil {
		t.Fatal(err)
	}
	if SyncPorts2() {
		t.Error("manual mode must not sync")
	}
	if p = loadPorts2(); p.TCP != "8080" || p.UDP != "53" {
		t.Errorf("manual ports changed: %+v", p)
	}
	pi := Ports2Info()
	if pi.Sync || pi.TCP != "8080" {
		t.Errorf("info: %+v", pi)
	}
}

// ---------------- П7: blobs ----------------

func TestBlobRegistry(t *testing.T) {
	if len(blobRegistry) != 56 {
		t.Fatalf("registry: %d blobs, want 56", len(blobRegistry))
	}
	seen := map[string]bool{}
	for _, d := range blobRegistry {
		if seen[d.Name] {
			t.Errorf("duplicate blob %s", d.Name)
		}
		seen[d.Name] = true
		if !strings.HasPrefix(d.Name, "blob_") || !strings.HasSuffix(d.File, ".bin") {
			t.Errorf("bad entry %+v", d)
		}
	}
	for _, d := range blobRegistry {
		if d.Name == "blob_stun" && !d.On {
			t.Error("blob_stun is enabled in the router config")
		}
	}
	if g := blobGroup("tls_clienthello_x.bin"); g != "TLS" {
		t.Errorf("group tls: %s", g)
	}
	if g := blobGroup("quic_initial_x.bin"); g != "QUIC" {
		t.Errorf("group quic: %s", g)
	}
	if g := blobGroup("stun.bin"); g != "Прочее" {
		t.Errorf("group other: %s", g)
	}
}

func TestBlobCheckAndAutoadd(t *testing.T) {
	p7State(t)
	body := "--filter-udp=443 --lua-desync=fake:blob=blob_stun --new\n--filter-tcp=443 --lua-desync=fake:blob=blob_custom_thing --new\n--filter-tcp=443 --lua-desync=fake:blob=fake_default_tls\n"
	if err := app.WriteText(body2Path(), body); err != nil {
		t.Fatal(err)
	}
	oldFetch := blobFetch
	defer func() { blobFetch = oldFetch }()
	blobFetch = func(ctx context.Context, url, dst string) error {
		if strings.HasSuffix(url, "/stun.bin") {
			return os.WriteFile(dst, []byte("stun"), 0o644)
		}
		return context.DeadlineExceeded
	}
	var log strings.Builder
	say := func(f string, a ...any) { log.WriteString(fmt.Sprintf(f, a...) + "\n") }
	r := checkBlobs2(context.Background(), say)
	// blob_stun downloaded; blob_custom_thing auto-added but not found anywhere;
	// fake_default_tls is a built-in and is not checked at all.
	if r.Need != 2 || r.Downloaded != 1 || r.Missing != 1 {
		t.Errorf("check: %+v\nlog:\n%s", r, log.String())
	}
	if !blobHave("stun.bin") {
		t.Error("stun.bin must be downloaded")
	}
	st := loadBlobState()
	if st.Extra["blob_custom_thing"] != "custom_thing.bin" {
		t.Errorf("autoadd: %+v", st.Extra)
	}
	bi := Blobs2Get()
	found := map[string]BlobInfo{}
	for _, it := range bi.Items {
		found[it.Name] = it
	}
	if !found["blob_stun"].Have || !found["blob_stun"].UsedOn {
		t.Errorf("stun info: %+v", found["blob_stun"])
	}
	if found["blob_custom_thing"].File != "custom_thing.bin" {
		t.Errorf("custom info: %+v", found["blob_custom_thing"])
	}
	// blob args only include enabled blobs with files
	args := blobArgs()
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--blob=blob_stun:@") || strings.Contains(joined, "blob_custom_thing") {
		t.Errorf("blob args: %v", args)
	}
	// set validation: a mismatched name set is rejected
	if err := Blobs2Set(map[string]bool{"blob_stun": true}); err == nil {
		t.Error("short blob set must be rejected")
	}
}
