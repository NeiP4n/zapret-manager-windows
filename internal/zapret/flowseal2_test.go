package zapret

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

const fs2SyntheticBat = `@echo off
cd /d "%~dp0"
start "zapret: general" /min "%BIN%winws2.exe" --wf-tcp-out=80,443,%GameFilterTCP% --wf-udp-out=443,%GameFilterUDP% %YoutubeWSOptions% ^
--lua-init=@"%LUA%blobs.lua" ^
--lua-init=@"%LUA%zapret-lib.lua" ^
--lua-init=@"%LUA%zapret-antidpi.lua" ^
--lua-init=@"%LUA%quic-upgrade.lua" ^
--template=i ^
--ipset-exclude="%LISTS%ipset-exclude.txt" --ipset-exclude="%LISTS%ipset-exclude-user.txt" ^
--new ^
--template=h ^
--hostlist-exclude="%LISTS%list-exclude.txt" --hostlist-exclude="%LISTS%list-exclude-user.txt" ^
--import=i ^
--new ^
%YoutubeWSProfile% ^
--name="Domain Quic" ^
--filter-udp=443 ^
--hostlist="%LISTS%list-general.txt"         --hostlist="%LISTS%list-general-user.txt" ^
--import=h ^
--payload=quic_initial ^
--lua-desync=fake:blob=quic_google:repeats=6 ^
--new ^
--name="GameFilter TCP" ^
--filter-tcp=%GameFilterTCP% ^
--ipset="%LISTS%ipset-all.txt" ^
--import=i ^
--payload=all ^
--lua-desync=multisplit:pos=1:seqovl=568:seqovl_pattern=tls_4pda:payload=all
`

func TestParseFlowseal2Synthetic(t *testing.T) {
	blk := ParseFlowseal2Bat("general", fs2SyntheticBat)
	if len(blk) != 5 { // marker + template i + template h + Domain Quic + GameFilter TCP
		t.Fatalf("lines = %d, want 5:\n%s", len(blk), Join(blk))
	}
	joined := Join(blk)
	for _, bad := range []string{"%LISTS%", "%GameFilter", "%YoutubeWS", "--wf-", "blobs.lua", "zapret-lib.lua", "list-exclude-user", "ipset-exclude-user", `"Domain`} {
		if strings.Contains(joined, bad) {
			t.Errorf("converted block still contains %q:\n%s", bad, joined)
		}
	}
	for _, want := range []string{
		"#general",
		"--template=i --ipset-exclude=" + FS2IpsetExclude + " --new",
		"--hostlist-exclude=" + ExcludeList,
		"--name=Domain_Quic",
		"--hostlist=" + FS2GeneralList,
		"--hostlist=" + UserList,
		"--lua-init=@lua/quic-upgrade.lua",
		"--filter-tcp=" + PortsGameTCP,
		"--ipset=" + FS2Ipset,
		"seqovl_pattern=tls_4pda",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("converted block misses %q:\n%s", want, joined)
		}
	}
}

// TestFlowseal2Corpus converts every .bat of the real 2.0.0 supply
// (ZM_FS2_DIR = unpacked zapret-discord-youtube 2.0.0 repo) and checks the
// invariants the contour relies on: all 24 strategies convert, every
// profile carries a desync or is a template, no bat plumbing survives, and
// every blob reference resolves to the Flowseal blob table, a winws2
// built-in, or an inline --blob of the same profile.
func TestFlowseal2Corpus(t *testing.T) {
	dir := os.Getenv("ZM_FS2_DIR")
	if dir == "" {
		t.Skip("set ZM_FS2_DIR")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "general*.bat"))
	sort.Strings(files)
	if len(files) != 24 {
		t.Fatalf("bats = %d, want 24", len(files))
	}
	refRx := regexp.MustCompile(`(?:blob|seqovl_pattern)=([A-Za-z0-9_]+)`)
	total := 0
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".bat")
		blk := ParseFlowseal2Bat(name, readFile(t, f))
		if blk == nil {
			t.Errorf("%s: no profiles", name)
			continue
		}
		total++
		// inline definitions are global to the whole winws2 run: both
		// --blob=name:... and --lua-init="name=..." code inits
		inline := map[string]bool{}
		for _, l := range blk[1:] {
			for _, m := range regexp.MustCompile(`--blob=([A-Za-z0-9_]+):`).FindAllStringSubmatch(l, -1) {
				inline[m[1]] = true
			}
			for _, m := range regexp.MustCompile(`--lua-init="?([A-Za-z0-9_]+)=`).FindAllStringSubmatch(l, -1) {
				inline[m[1]] = true
			}
		}
		for _, l := range blk[1:] {
			if !strings.Contains(l, "--lua-desync=") && !strings.Contains(l, "--template=") {
				t.Errorf("%s: profile without desync/template: %s", name, l)
			}
			for _, bad := range []string{"%LISTS%", "%GameFilter", "%YoutubeWS", "--wf-", "%BIN%", "%LUA%"} {
				if strings.Contains(l, bad) {
					t.Errorf("%s: %q survived conversion: %s", name, bad, l)
				}
			}
			for _, m := range refRx.FindAllStringSubmatch(l, -1) {
				n := m[1]
				if _, ok := fsBlobFiles[n]; ok || inline[n] || strings.HasPrefix(n, "fake_default_") {
					continue
				}
				t.Errorf("%s: unresolved blob ref %q in: %s", name, n, l)
			}
		}
	}
	if total != 24 {
		t.Errorf("converted %d of 24", total)
	}
}

func TestYoutubeWSModes(t *testing.T) {
	if got := YoutubeWSMode(); got != "ws-disorder" {
		t.Errorf("default mode = %q, want ws-disorder (Flowseal 2.0.0 default)", got)
	}
	for _, m := range []string{"ws-disorder", "ws-disorder2", "ws-fake"} {
		p := youtubeWSProfile(m)
		for _, want := range []string{"--name=GooglevideoWS", "--hostlist-domains=googlevideo.com", "wssize_first_retry", "wssize_compensate", "--lua-desync=wssize:wsize=1:scale=1"} {
			if !strings.Contains(p, want) {
				t.Errorf("%s profile misses %q: %s", m, want, p)
			}
		}
		if !strings.HasSuffix(p, " --new") {
			t.Errorf("%s profile must end with --new", m)
		}
	}
	if p := youtubeWSProfile("ws-fake"); !strings.Contains(p, "fake:blob=gz:") {
		t.Errorf("ws-fake profile misses the gz fake: %s", p)
	}
	if g := youtubeWSGlobals("ws-fake"); len(g) != 3 {
		t.Errorf("ws-fake globals = %v, want wf-tcp-empty + ipcache + gz blob", g)
	}
	if g := youtubeWSGlobals("ws-disorder"); len(g) != 2 {
		t.Errorf("ws-disorder globals = %v, want 2", g)
	}
	if err := SetYoutubeWS("bogus"); err == nil {
		t.Error("SetYoutubeWS accepted a bogus mode")
	}
}

// TestBuild2ArgsYoutubeWS checks the WS wiring in the real args builder:
// profile present and globals set when the mode is on and the lua files
// are delivered; completely absent when off.
func TestBuild2ArgsYoutubeWS(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set ZM_BASE")
	}
	luaDir := filepath.Join(app.BinZapret2, "lua")
	_ = os.MkdirAll(luaDir, 0o755)
	for _, f := range []string{"wssize-compensate.lua", "wssize-retry.lua"} {
		if err := app.WriteText(filepath.Join(luaDir, f), "-- test\n"); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.WriteText(body2Path(), default2Opt[0]); err != nil {
		t.Fatal(err)
	}
	defer app.Update(func(s *app.Settings) { s.YoutubeWS = "" })

	app.Update(func(s *app.Settings) { s.YoutubeWS = "off" })
	args, err := build2Args()
	if err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(args, " "); strings.Contains(joined, "GooglevideoWS") || strings.Contains(joined, "--wf-tcp-empty") {
		t.Errorf("WS off but args contain WS pieces: %s", joined)
	}

	app.Update(func(s *app.Settings) { s.YoutubeWS = "ws-disorder" })
	args, err = build2Args()
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--wf-tcp-empty=1", "--ipcache-hostname=1", "wssize-retry.lua", "--name=GooglevideoWS", "multidisorder:pos=1,midsld-1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("WS on but args miss %q", want)
		}
	}
	// the WS profile must precede the strategy profiles
	if strings.Index(joined, "GooglevideoWS") > strings.Index(joined, "--filter-l7=http") {
		t.Errorf("GooglevideoWS is not prepended:\n%s", joined)
	}
}

// TestFSBlobArgs checks that Flowseal blob definitions follow payload
// presence in files/fake.
func TestFSBlobArgs(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set ZM_BASE")
	}
	// Other tests seed the shared fake directory. Check presence against an
	// empty directory so this test does not depend on execution order.
	oldFakeDir := app.FakeDir
	app.FakeDir = t.TempDir()
	t.Cleanup(func() { app.FakeDir = oldFakeDir })
	_ = os.MkdirAll(app.FakeDir, 0o755)
	if err := app.WriteText(filepath.Join(app.FakeDir, "quic_initial_www_google_com_3.bin"), "x"); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range fsBlobArgs() {
		if strings.HasPrefix(a, "--blob=quic_google3:@") {
			found = true
		}
		if strings.HasPrefix(a, "--blob=quic_google2:") {
			t.Errorf("quic_google2 defined without its file: %s", a)
		}
	}
	if !found {
		t.Error("quic_google3 not defined although its file exists")
	}
}
