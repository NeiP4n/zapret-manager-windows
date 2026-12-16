package zapret

import (
	"context"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// A trimmed StrGVideo fixture: the real gVideo1/gVideo3 bodies from the current
// original list (router paths; the seed normalizes them like DownloadGVideo does).
const gvideoFixture = `#gVideo1
--filter-tcp=443
--filter-l7=tls
--hostlist-domains=googlevideo.com
--dpi-desync=fake,multidisorder
--dpi-desync-fake-tls=/opt/zapret/files/fake/tls_clienthello_www_google_com.bin
--dpi-desync-fake-tls-mod=rnd
--dpi-desync-fooling=badseq,badsum
--dpi-desync-badseq-increment=0
--dpi-desync-badack-increment=-66000
--dpi-desync-split-pos=1,2,3,5,105,host+5,sld-1,endsld-5,endsld
#gVideo3
--filter-tcp=443
--hostlist-domains=googlevideo.com
--dpi-desync=multidisorder
--dpi-desync-split-pos=1,midsld
--wssize=1:1
--wssize-cutoff=n8
`

func seedGVideo(t *testing.T) {
	t.Helper()
	if err := app.WriteText(gvideoFile(), NormalizePaths(gvideoFixture)); err != nil {
		t.Fatal(err)
	}
}

func TestGVideoIDsAndBlock(t *testing.T) {
	p1aState(t)
	seedGVideo(t)
	ids := GVideoIDs()
	if len(ids) != 2 || ids[0] != 1 || ids[1] != 3 {
		t.Fatalf("ids: %v", ids)
	}
	if got := GVideoList(); len(got) != 2 || got[0] != "gVideo1" || got[1] != "gVideo3" {
		t.Fatalf("list: %v", got)
	}
	blk := gvideoBlockLines(1)
	if blk == nil || blk[0] != "#gvideo1" {
		t.Fatalf("block marker: %v", blk)
	}
	if !strings.Contains(Join(blk), "--dpi-desync-fake-tls="+FK+"tls_clienthello_www_google_com.bin") {
		t.Errorf("paths not normalized:\n%s", Join(blk))
	}
	if strings.Contains(Join(blk), "/opt/zapret") {
		t.Errorf("router path leaked:\n%s", Join(blk))
	}
	if gvideoBlockLines(2) != nil {
		t.Errorf("gVideo2 must not exist in the fixture")
	}
	if !gvideoValid(3) || gvideoValid(2) {
		t.Errorf("validity: 3 must be valid, 2 must not")
	}
}

func TestGVideoSyncPlacement(t *testing.T) {
	p1aState(t)
	seedGVideo(t)
	main := []string{"#v7", "--filter-tcp=443", "--dpi-desync=fake"}

	// off: body untouched, and a stale block is cut
	if got := gvideoSync(main); Join(got) != Join(main) {
		t.Errorf("sync while off changed the body:\n%s", Join(got))
	}
	stale := append(append([]string{}, gvideoBlockLines(1)...), "--new")
	stale = append(stale, main...)
	if got := gvideoSync(stale); Join(got) != Join(main) {
		t.Errorf("sync while off must cut the block:\n%s", Join(got))
	}

	// on: the block goes after the leading name comment, before the first profile
	app.Update(func(s *app.Settings) { s.GVideo = 1 })
	got := gvideoSync(main)
	want := append([]string{"#v7"}, gvideoBlockLines(1)...)
	want = append(want, "--new", "--filter-tcp=443", "--dpi-desync=fake")
	if Join(got) != Join(want) {
		t.Fatalf("placement:\n%s\nwant:\n%s", Join(got), Join(want))
	}
	// idempotent: an in-place block is left alone (router: _zo_gv_ok)
	if again := gvideoSync(got); Join(again) != Join(got) {
		t.Errorf("re-sync moved the block:\n%s", Join(again))
	}
	// a block in the wrong position is re-put at the top
	misplaced := append(append([]string{}, main...), "--new")
	misplaced = append(misplaced, gvideoBlockLines(1)...)
	if fixed := gvideoSync(misplaced); Join(fixed) != Join(want) {
		t.Errorf("misplaced block not fixed:\n%s", Join(fixed))
	}
	// switching the number replaces the block
	app.Update(func(s *app.Settings) { s.GVideo = 3 })
	got = gvideoSync(got)
	if gvideoCur(got) != 3 || strings.Count(Join(got), "#gvideo") != 1 {
		t.Errorf("switch to gVideo3:\n%s", Join(got))
	}
	// a selection missing from the list leaves the body untouched (router: _gv_ok fails)
	app.Update(func(s *app.Settings) { s.GVideo = 2 })
	if untouched := gvideoSync(got); Join(untouched) != Join(got) {
		t.Errorf("invalid selection must not touch the body:\n%s", Join(untouched))
	}
}

func TestGVideoAfterDoh(t *testing.T) {
	p1aState(t)
	seedGVideo(t)
	app.Update(func(s *app.Settings) { s.GVideo = 1; s.DohOn = true })
	body := syncBlocks([]string{"#v7", "--filter-tcp=443", "--dpi-desync=fake"})
	di, gi := -1, -1
	for i, l := range body {
		if l == "#DoH" {
			di = i
		}
		if l == "#gvideo1" {
			gi = i
		}
	}
	if di != 0 || gi < 0 || gi < di {
		t.Fatalf("order must be #DoH first, #gvideo1 after (di=%d gi=%d):\n%s", di, gi, Join(body))
	}
	// enabling DoH after gVideo (the restart order: gv sync, then doh) keeps one block
	app.Update(func(s *app.Settings) { s.DohOn = false })
	plain := gvideoSync([]string{"#v7", "--filter-tcp=443", "--dpi-desync=fake"})
	app.Update(func(s *app.Settings) { s.DohOn = true })
	both := syncBlocks(plain)
	if strings.Count(Join(both), "#gvideo1") != 1 || !dohOn(both) {
		t.Errorf("doh enabled after gv:\n%s", Join(both))
	}
}

func TestGVideoSetOptAndSurvivesSetV(t *testing.T) {
	p1aState(t)
	// The restart validates the exclusion list just as a real launch does.
	// Supply the local fixture instead of depending on a previous download.
	if err := app.WriteText(ListPath(ExcludeList), ""); err != nil {
		t.Fatal(err)
	}
	seedGVideo(t)
	_ = SaveBody([]string{"--filter-tcp=443"})
	ctx := context.Background()
	if err := SetOpt("gv", "abc", ctx); err == nil || !strings.Contains(err.Error(), "неизвестное значение") {
		t.Errorf("gv abc: %v", err)
	}
	if err := SetOpt("gv", "2", ctx); err == nil || !strings.Contains(err.Error(), "варианта gVideo2 нет в списке") {
		t.Errorf("gv 2: %v", err)
	}
	if err := SetOpt("gv", "1", ctx); err != nil {
		t.Fatal(err)
	}
	if got := LoadBody(); gvideoCur(got) != 1 {
		t.Fatalf("block not applied:\n%s", Join(got))
	}
	if err := SetV(3); err != nil {
		t.Fatal(err)
	}
	if got := LoadBody(); gvideoCur(got) != 1 {
		t.Errorf("gVideo lost on strategy change:\n%s", Join(got))
	}
	st := GetStatus()
	if st.Gv != "1" || st.GvWant != "1" || st.GvList != "1 3" {
		t.Errorf("status: gv=%q want=%q list=%q", st.Gv, st.GvWant, st.GvList)
	}
	if err := SetOpt("gv", "off", ctx); err != nil {
		t.Fatal(err)
	}
	if got := LoadBody(); gvideoCur(got) != 0 {
		t.Errorf("block still present after gv off:\n%s", Join(got))
	}
	if app.S().GVideo != 0 {
		t.Errorf("Settings.GVideo not cleared")
	}
}

func TestGVideoNameAndTargets(t *testing.T) {
	p1aState(t)
	seedGVideo(t)
	body := append([]string{"#v7"}, gvideoBlockLines(1)...)
	body = append(body, "--new", "--filter-tcp=443")
	if name := Name(body); name != "v7 gVideo1" {
		t.Errorf("name: %q", name)
	}
	ts := GVideoTargets()
	if len(ts) == 0 {
		t.Fatal("no googlevideo targets")
	}
	for _, tg := range ts {
		if !strings.Contains(tg.Name, "googlevideo.com") {
			t.Errorf("non-googlevideo target in gvonly set: %s", tg.Name)
		}
	}
}
