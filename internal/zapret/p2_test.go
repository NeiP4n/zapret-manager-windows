package zapret

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// P2 fixtures: a StrV subset whose v1/v3 bodies deliberately differ from the
// baked ones (the list must win), and a StrDiscord with only Dv2 (every other
// number must fall back to the baked body — the migration safety net).
const vFixture = `#v1
--filter-tcp=443
--hostlist-exclude=lists/zapret-hosts-user-exclude.txt
--dpi-desync=split2
--dpi-desync-split-seqovl=681
#v3
--filter-tcp=443
--dpi-desync=fake
--dpi-desync-repeats=6
`

const dvFixture = `#Dv2
--filter-tcp=2053,2083,2087,2096,8443
--hostlist-domains=discord.media
--dpi-desync=fake
`

func seedVDv(t *testing.T) {
	t.Helper()
	if err := app.WriteText(vFile(), vFixture); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(dvFile(), dvFixture); err != nil {
		t.Fatal(err)
	}
	// the package tests share one state dir: leave it as clean as we found it
	t.Cleanup(func() {
		app.Remove(vFile(), dvFile())
	})
}

func TestStrListWinsAndBakedFallback(t *testing.T) {
	p1aState(t)
	// no lists downloaded: everything resolves from the baked tables
	if ids := VIds(); len(ids) != 10 || ids[0] != 1 || ids[9] != 10 {
		t.Fatalf("baked VIds: %v", ids)
	}
	if ids := DvIds(); len(ids) != 17 || ids[16] != 17 {
		t.Fatalf("baked DvIds: %v", ids)
	}
	if got := VRangeLabel(); got != "v1–v10" {
		t.Fatalf("range label: %q", got)
	}
	seedVDv(t)
	// ids now come from the lists, not the baked constants
	if ids := VIds(); len(ids) != 2 || ids[0] != 1 || ids[1] != 3 {
		t.Fatalf("list VIds: %v", ids)
	}
	if ids := DvIds(); len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("list DvIds: %v", ids)
	}
	if got := VList(); len(got) != 2 || got[1] != "v3" {
		t.Fatalf("VList: %v", got)
	}
	if got := DvList(); len(got) != 1 || got[0] != "Dv2" {
		t.Fatalf("DvList: %v", got)
	}
	// a number the list carries resolves to the LIST body, not the baked one
	if got := StrategyV(1); Join(got) != "#v1\n--filter-tcp=443\n--hostlist-exclude=lists/zapret-hosts-user-exclude.txt\n--dpi-desync=split2\n--dpi-desync-split-seqovl=681" {
		t.Errorf("StrategyV(1) must come from the list:\n%s", Join(got))
	}
	if got := StrategyDv(2); Join(got) != "--filter-tcp=2053,2083,2087,2096,8443\n--hostlist-domains=discord.media\n--dpi-desync=fake" {
		t.Errorf("StrategyDv(2) must come from the list:\n%s", Join(got))
	}
	// a number the list dropped still resolves to the baked body (migration)
	if got := StrategyV(2); Join(got) != Join(vStrategies[2]) {
		t.Errorf("StrategyV(2) must fall back to baked:\n%s", Join(got))
	}
	if got := StrategyDv(5); Join(got) != Join(append(append([]string{}, dvCommon...), dvStrategies[5]...)) {
		t.Errorf("StrategyDv(5) must fall back to baked:\n%s", Join(got))
	}
	if !vKnown(1) || !vKnown(2) || vKnown(99) {
		t.Errorf("vKnown: 1 list, 2 baked, 99 neither")
	}
	if !dvKnown(2) || !dvKnown(5) || dvKnown(99) {
		t.Errorf("dvKnown: 2 list, 5 baked, 99 neither")
	}
}

func TestStrListSettersMigration(t *testing.T) {
	p1aState(t)
	seedVDv(t)
	_ = SaveBody([]string{"--filter-tcp=443"})
	// v2 is not in the downloaded list — the baked body must apply, not an error
	if err := SetV(2); err != nil {
		t.Fatal(err)
	}
	if got := LoadBody(); !strings.HasPrefix(Join(got), "#v2\n") {
		t.Fatalf("SetV(2) body:\n%s", Join(got))
	}
	// Dv5 likewise: absent from the list, present in the baked table
	if err := SetDiscord("5"); err != nil {
		t.Fatal(err)
	}
	if got := LoadBody(); !strings.Contains(Join(got), "#Dv5") {
		t.Fatalf("SetDiscord(5) body:\n%s", Join(got))
	}
	// numbers that exist nowhere are refused explicitly
	if err := SetV(99); err == nil || !strings.Contains(err.Error(), "не найдена") {
		t.Errorf("SetV(99): %v", err)
	}
	if err := SetDiscord("99"); err == nil || !strings.Contains(err.Error(), "нет в списке") {
		t.Errorf("SetDiscord(99): %v", err)
	}
	if st := DiscordStatus(); len(st.Available) != 1 || st.Available[0] != "Dv2" {
		t.Errorf("DiscordStatus.Available must come from the list: %v", st.Available)
	}
}

func TestNormalizeStrList(t *testing.T) {
	got, err := normalizeStrList("#v1\r\n  --filter-tcp=443 \t\n\n#v2\n--dpi-desync=fake\n")
	if err != nil {
		t.Fatal(err)
	}
	if got != "#v1\n--filter-tcp=443\n#v2\n--dpi-desync=fake\n" {
		t.Errorf("normalized: %q", got)
	}
	for name, bad := range map[string]string{
		"html":    "<!DOCTYPE html>\n#v1\n--filter-tcp=443\n",
		"quote":   "#v1\n--filter-tcp=443\n--x='y'\n",
		"nomark":  "--filter-tcp=443\n--dpi-desync=fake\n",
		"noopt":   "#v1\n#v2\n",
		"empty":   "  \n\n",
		"garbage": "404: Not Found\n",
	} {
		if _, err := normalizeStrList(bad); err == nil {
			t.Errorf("%s: must be rejected", name)
		}
	}
}

// TestBakedMatchesDownloadedLists is the P2 migration guarantee: every baked
// v/Dv number must resolve to the very same body in the current downloaded
// lists, so an existing user's first strategy switch after the update changes
// nothing silently. Run with ZM_V=<StrV> ZM_DV=<StrDiscord> (the original's
// current files); skipped without them.
func TestBakedMatchesDownloadedLists(t *testing.T) {
	vp, dvp := os.Getenv("ZM_V"), os.Getenv("ZM_DV")
	if vp == "" || dvp == "" {
		t.Skip("set ZM_V and ZM_DV")
	}
	vtext, err := normalizeStrList(readFile(t, vp))
	if err != nil {
		t.Fatalf("StrV: %v", err)
	}
	vtext = NormalizePaths(vtext)
	for n, baked := range vStrategies {
		blk := findBlock(vtext, fmt.Sprintf("v%d", n))
		if len(blk) == 0 {
			t.Errorf("v%d: baked number missing from the current StrV — fallback keeps it, but the drift must be known", n)
			continue
		}
		if Join(blk) != Join(baked) {
			t.Errorf("v%d body differs between baked and StrV:\n--- baked\n%s\n--- list\n%s", n, Join(baked), Join(blk))
		}
	}
	dvtext, err := normalizeStrList(readFile(t, dvp))
	if err != nil {
		t.Fatalf("StrDiscord: %v", err)
	}
	dvtext = NormalizePaths(dvtext)
	for n, bakedTail := range dvStrategies {
		blk := findBlock(dvtext, fmt.Sprintf("Dv%d", n))
		if len(blk) <= 1 {
			t.Errorf("Dv%d: baked number missing from the current StrDiscord — fallback keeps it, but the drift must be known", n)
			continue
		}
		want := append(append([]string{}, dvCommon...), bakedTail...)
		if Join(blk[1:]) != Join(want) {
			t.Errorf("Dv%d body differs between baked and StrDiscord:\n--- baked\n%s\n--- list\n%s", n, Join(want), Join(blk[1:]))
		}
	}
}

func TestZipIntact(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.zip")
	f, err := os.Create(good)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("general.bat")
	_, _ = w.Write([]byte("--filter-tcp=443\n"))
	_ = zw.Close()
	_ = f.Close()
	if !zipIntact(good) {
		t.Errorf("a valid zip must pass the integrity check")
	}
	data, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.zip")
	if err := os.WriteFile(bad, data[:len(data)-10], 0o644); err != nil {
		t.Fatal(err)
	}
	if zipIntact(bad) {
		t.Errorf("a truncated zip must fail the integrity check")
	}
	if zipIntact(filepath.Join(dir, "absent.zip")) {
		t.Errorf("a missing file must fail the integrity check")
	}
}
