package zapret

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Package 1.3.3 regression tests: the file validator (live bug — a Flowseal
// strategy referencing a fake that is not in the bol-van core supply killed
// winws instantly with an empty log), the canonical delivery pairs, the
// settings rollback on rejection, and the winws-only crash enrichment.

// NOTE on tls_clienthello_www_sferum_ru.bin (the live bug): it IS in the
// pair set's destination view (identity pair from fsRefreshFakes — an
// archive refresh can put it on disk), but flowsealDeliverable excludes it:
// on per-file installs nothing delivers it, which is exactly the gap the
// setter gate catches and the p1a fixture relies on.

func TestMissingArgFilesTable(t *testing.T) {
	p1aState(t)
	base := filepath.Clean(app.Base) + string(filepath.Separator)
	_ = os.MkdirAll(app.FakeDir, 0o755)
	_ = os.MkdirAll(app.ListsDir, 0o755)
	have := filepath.Join(app.FakeDir, "have.bin")
	if err := os.WriteFile(have, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	miss := filepath.Join(app.FakeDir, "nope.bin")
	got := missingArgFiles([]string{
		"--dpi-desync-fake-tls=" + have,                            // exists
		"--dpi-desync-fake-tls=" + miss,                            // missing
		"--dpi-desync-fake-quic=@" + miss,                          // @-form, same missing file (dedup)
		"--hostlist=" + filepath.Join(app.ListsDir, "gone.txt"),    // missing list
		"--wf-tcp=80,443",                                          // not a path
		"--dpi-desync-fake-tls=0x00000000",                         // hex blob, not a path
		"--dpi-desync-split-pos=1,midsld",                          // not a path
		"--hostlist=" + filepath.Join(os.TempDir(), "outside.txt"), // outside Base: never checked
		"--dpi-desync-fake-tls=" + base + "rel.bin",                // under Base, missing
	})
	want := map[string]bool{"gone.txt": true, "nope.bin": true, "rel.bin": true}
	if len(got) != len(want) {
		t.Fatalf("missingArgFiles = %v, want keys of %v", got, want)
	}
	for _, g := range got {
		if !want[g] {
			t.Fatalf("unexpected entry %q in %v", g, got)
		}
	}
	if !sortStringsIsSorted(got) {
		t.Fatalf("result not sorted: %v", got)
	}
}

func sortStringsIsSorted(s []string) bool {
	for i := 1; i < len(s); i++ {
		if s[i-1] > s[i] {
			return false
		}
	}
	return true
}

// Every FK file referenced by every built-in body must be deliverable:
// either the bol-van core ships it, or the Flowseal payload pair set does.
func TestBuiltinBodiesFakesDeliverable(t *testing.T) {
	p1aState(t)
	var bodies [][]string
	for n := 1; n <= 10; n++ {
		bodies = append(bodies, StrategyV(n))
	}
	for n := 1; n <= 17; n++ {
		bodies = append(bodies, StrategyDv(n))
	}
	bodies = append(bodies,
		strategyGvFake(1, ""), strategyGvFake(2, ""),
		strategyTCPCommon(), yvDefault(), udp443Block(), discordBlock())
	for bi, body := range bodies {
		for _, line := range body {
			for _, f := range strings.Fields(line) {
				f = strings.Trim(f, `"`)
				if !strings.HasPrefix(f, "--") {
					continue
				}
				i := strings.Index(f, "=")
				if i < 0 {
					continue
				}
				v := strings.TrimPrefix(f[i+1:], "@")
				if !strings.HasPrefix(v, FK) {
					continue
				}
				name := strings.TrimPrefix(v, FK)
				if !flowsealDeliverable(name) {
					t.Errorf("body %d references undeliverable fake %q", bi, name)
				}
			}
		}
	}
}

func TestPayloadPairsRenames(t *testing.T) {
	dst := flowsealPayloadDst()
	for _, name := range []string{"4pda.bin", "tls_clienthello_www_onetrust_com.bin",
		"stun2.bin", "quic_initial_tencent_com.bin", "tls_clienthello_max_ru.bin", "tls_clienthello_4pda_to.bin"} {
		if !dst[name] {
			t.Errorf("payload dst set misses %q", name)
		}
	}
	var renames int
	for _, p := range flowsealPayloadPairs() {
		if p.Src != p.Dst {
			renames++
		}
	}
	if renames != 2 {
		t.Errorf("rename pairs = %d, want exactly 2 (4pda, onetrust)", renames)
	}
}

// The live-bug regression: a body referencing a missing fake is rejected by
// the setter path, the saved body stays the old one, Settings roll back.
func TestMutateRejectsMissingFake(t *testing.T) {
	p1aState(t)
	old := []string{"--filter-tcp=443", "--dpi-desync=split2"}
	if err := SaveBody(old); err != nil {
		t.Fatal(err)
	}
	before := app.S()
	err := mutate(func(body []string) ([]string, error) {
		app.Update(func(s *app.Settings) { s.FlowsealName = "changed-by-fn" })
		return []string{"--filter-tcp=443", "--dpi-desync=fake",
			"--dpi-desync-fake-tls=" + FK + "tls_clienthello_www_sferum_ru.bin"}, nil
	})
	var mf *MissingFilesError
	if !errors.As(err, &mf) {
		t.Fatalf("mutate error = %v, want *MissingFilesError", err)
	}
	if len(mf.Files) != 1 || mf.Files[0] != "tls_clienthello_www_sferum_ru.bin" {
		t.Fatalf("missing files = %v", mf.Files)
	}
	if got := LoadBody(); strings.Join(got, "\n") != strings.Join(old, "\n") {
		t.Fatalf("body changed despite rejection:\n%v", got)
	}
	if app.S().FlowsealName != before.FlowsealName {
		t.Fatalf("settings not rolled back: FlowsealName %q, want %q", app.S().FlowsealName, before.FlowsealName)
	}
}

// The raw-editor path: DohOn written by mutateRaw before validation must
// roll back too when the body is rejected. The body carries no #DoH block
// (so DohOn flips true→false inside mutateRaw) and references the missing
// fake in a plain section (a reference inside the #DoH block itself would
// be regenerated by dohSync before validation).
func TestMutateRawRejectsAndRestoresDoh(t *testing.T) {
	p1aState(t)
	if err := SaveBody([]string{"--filter-tcp=443"}); err != nil {
		t.Fatal(err)
	}
	app.Update(func(s *app.Settings) { s.DohOn = true })
	err := mutateRaw(func(body []string) ([]string, error) {
		return []string{"--filter-tcp=443", "--dpi-desync=fake",
			"--dpi-desync-fake-tls=" + FK + "tls_clienthello_www_sferum_ru.bin"}, nil
	})
	var mf *MissingFilesError
	if !errors.As(err, &mf) {
		t.Fatalf("mutateRaw error = %v, want *MissingFilesError", err)
	}
	if !app.S().DohOn {
		t.Fatal("DohOn not restored to true after rejection")
	}
}

// Restart with a body referencing a missing fake: error names the file and
// the process is never started (winws stays absent in the sandbox anyway —
// the assertion is that Restart returns the typed error, not a start).
func TestRestartRejectsMissingFake(t *testing.T) {
	p1aState(t)
	publishTestPolicy(t, RoutingPolicyFiles{IPExclude: "198.18.0.1/16\n"})
	app.Update(func(s *app.Settings) { s.ZapretEnabled = true })
	if err := SaveBody([]string{"--filter-tcp=443", "--dpi-desync=fake",
		"--dpi-desync-fake-tls=" + FK + "tls_clienthello_www_sferum_ru.bin"}); err != nil {
		t.Fatal(err)
	}
	err := Restart()
	var mf *MissingFilesError
	if !errors.As(err, &mf) {
		t.Fatalf("Restart error = %v, want *MissingFilesError", err)
	}
}

// crashError is pure: the winws enrichment lives in crashErr, so here we pin
// the base text shape both engines share.
func TestCrashErrorBaseText(t *testing.T) {
	msg := crashError("winws", crashFacts{ExeName: "winws.exe"})
	if !strings.Contains(msg, "winws завершился сразу после запуска.") {
		t.Fatalf("base crash text: %q", msg)
	}
	if !strings.Contains(msg, "Вывод процесса пуст") {
		t.Fatalf("empty-tail note missing: %q", msg)
	}
}
