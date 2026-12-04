package zapret

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------------- Zapret2 blobs (router: z2_blob_* in the backend) ----------------
//
// A blob is a named fake payload: strategies reference it as blob=<name> or
// pattern=<name>, and winws2 loads the file through a --blob=<name>:@<file>
// definition (see build2Args). The registry mirrors the blob sections of the
// router's /etc/config/zapret2 (zapret2_blobs_data.go). Blobs a strategy
// references but the registry does not know are auto-added with the file
// <name minus "blob_">.bin, like the router's _z2_blob_autoadd. The check
// downloads only blobs the strategies actually use, from the router's four
// sources in its order; unused blobs are never fetched.

var blobSources = []struct{ name, base string }{
	{"Flowseal", "https://github.com/Flowseal/zapret-discord-youtube/raw/refs/heads/main/bin"},
	{"zapret", "https://github.com/bol-van/zapret/raw/refs/heads/master/files/fake"},
	{"zapret2", "https://github.com/bol-van/zapret2/raw/refs/heads/master/files/fake"},
	{"Zapret Manager", "https://github.com/StressOzz/Zapret-Manager/raw/refs/heads/main/files"},
}

// blobFetch downloads one blob file; a seam for tests.
var blobFetch = func(ctx context.Context, url, dst string) error {
	return app.Download(ctx, url, dst, 2, nil)
}

type blobState struct {
	On    map[string]bool   `json:"on"`
	Extra map[string]string `json:"extra"` // auto-added: name -> file
}

var blobsKV = app.NewKV("zapret2_blobs")

func loadBlobState() blobState {
	st := blobState{}
	blobsKV.Load(&st)
	if st.On == nil {
		st.On = map[string]bool{}
	}
	if st.Extra == nil {
		st.Extra = map[string]string{}
	}
	return st
}

func blobGroup(file string) string {
	switch {
	case strings.HasPrefix(file, "tls_"):
		return "TLS"
	case strings.HasPrefix(file, "quic"):
		return "QUIC"
	default:
		return "Прочее"
	}
}

// blobDefs is the effective registry: the built-in table plus auto-added
// entries (in name order after the table).
func blobDefs(st blobState) []blobDef {
	out := append([]blobDef{}, blobRegistry...)
	var extra []string
	known := map[string]bool{}
	for _, d := range blobRegistry {
		known[d.Name] = true
	}
	for n := range st.Extra {
		if !known[n] {
			extra = append(extra, n)
		}
	}
	sort.Strings(extra)
	for _, n := range extra {
		out = append(out, blobDef{Name: n, File: st.Extra[n], On: true})
	}
	return out
}

func blobOn(st blobState, d blobDef) bool {
	if v, ok := st.On[d.Name]; ok {
		return v
	}
	return d.On
}

var (
	blobRefRx    = regexp.MustCompile(`blob_[A-Za-z0-9_]+`)
	builtInRefRx = regexp.MustCompile(`fake_default_[a-z0-9_]+`)
)

// blobRefs scans the strategy profiles for blob references, like the
// router's scan: refs maps a blob name to the profiles using it, split by
// whether the referencing profile is enabled. fake_default_* names are
// winws2 built-ins: they need no file and no registry entry.
func blobRefs() (refs map[string][]string, refsOn map[string]bool) {
	refs = map[string][]string{}
	refsOn = map[string]bool{}
	profs := profiles2(parse2Body(Opt2Get()))
	for _, p := range profs {
		label := prof2Label(p)
		seen := map[string]bool{}
		for _, m := range blobRefRx.FindAllString(p.code(), -1) {
			if seen[m] {
				continue
			}
			seen[m] = true
			refs[m] = append(refs[m], label)
			if p.on() {
				refsOn[m] = true
			}
		}
	}
	return refs, refsOn
}

// autoaddBlobs registers blobs the strategies reference but the registry
// does not know (router: _z2_blob_autoadd) and returns their names.
func autoaddBlobs(st *blobState) []string {
	refs, _ := blobRefs()
	known := map[string]bool{}
	for _, d := range blobDefs(*st) {
		known[d.Name] = true
	}
	var added []string
	for name := range refs {
		if !known[name] {
			st.Extra[name] = strings.TrimPrefix(name, "blob_") + ".bin"
			added = append(added, name)
		}
	}
	sort.Strings(added)
	if len(added) > 0 {
		_ = blobsKV.Save(st)
	}
	return added
}

type BlobInfo struct {
	Name   string   `json:"name"`
	File   string   `json:"file"`
	Group  string   `json:"group"`
	On     bool     `json:"on"`
	Have   bool     `json:"have"`
	Used   []string `json:"used"`
	UsedOn bool     `json:"used_on"`
}

type BlobsInfo struct {
	Items   []BlobInfo `json:"items"`
	Total   int        `json:"total"`
	Enabled int        `json:"enabled"`
}

func blobHave(file string) bool {
	if file == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(app.FakeDir, file))
	return err == nil && fi.Size() > 0
}

func Blobs2Get() BlobsInfo {
	st := loadBlobState()
	autoaddBlobs(&st)
	refs, refsOn := blobRefs()
	bi := BlobsInfo{}
	for _, d := range blobDefs(st) {
		on := blobOn(st, d)
		bi.Items = append(bi.Items, BlobInfo{
			Name: d.Name, File: d.File, Group: blobGroup(d.File), On: on,
			Have: blobHave(d.File), Used: refs[d.Name], UsedOn: refsOn[d.Name],
		})
		if on {
			bi.Enabled++
		}
	}
	bi.Total = len(bi.Items)
	return bi
}

// Blobs2Set saves only the enabled flags (router: z2_blob_set — bodies and
// paths are never touched). The name set must match the registry exactly.
func Blobs2Set(on map[string]bool) error {
	st := loadBlobState()
	autoaddBlobs(&st)
	defs := blobDefs(st)
	if len(on) != len(defs) {
		return fmt.Errorf("список блобов не совпадает с текущим — перечитайте карточку")
	}
	for _, d := range defs {
		if _, ok := on[d.Name]; !ok {
			return fmt.Errorf("список блобов не совпадает с текущим — перечитайте карточку")
		}
	}
	old := st
	st.On = on
	if err := blobsKV.Save(&st); err != nil {
		return err
	}
	if err := Restart2(); err != nil {
		_ = blobsKV.Save(&old)
		_ = Restart2()
		return fmt.Errorf("%v — прежние флаги блобов возвращены", err)
	}
	return nil
}

// blobArgs builds the --blob definitions for winws2: enabled blobs whose
// file is present, in registry order, plus the Flowseal 2.0.0 blob names
// (flowseal2.go) whose payload is present.
func blobArgs() []string {
	st := loadBlobState()
	var args []string
	for _, d := range blobDefs(st) {
		if blobOn(st, d) && blobHave(d.File) {
			args = append(args, "--blob="+d.Name+":@"+filepath.Join(app.FakeDir, d.File))
		}
	}
	return append(args, fsBlobArgs()...)
}

type blobCheckResult struct {
	Need, Present, Downloaded, Missing, Off, NoPath int
	MissingNames, OffNames                          []string
}

// checkBlobs2 verifies the blobs the strategies use and downloads the
// missing ones (router: _z2_blob_verify). say receives the log lines.
func checkBlobs2(ctx context.Context, say func(string, ...any)) blobCheckResult {
	st := loadBlobState()
	for _, n := range autoaddBlobs(&st) {
		say("   + %s — добавлен в список блобов", n)
	}
	refs, refsOn := blobRefs()
	say("==> Проверка блобов Zapret2")
	var r blobCheckResult
	_ = os.MkdirAll(app.FakeDir, 0o755)
	for _, d := range blobDefs(st) {
		usedBy, used := refs[d.Name]
		if !used {
			continue
		}
		r.Need++
		switch {
		case d.File == "":
			r.NoPath++
			say("   !! %s — не указан файл", d.Name)
		case blobHave(d.File):
			r.Present++
			say("   ✓ %s", d.File)
		default:
			got := false
			for _, s := range blobSources {
				dst := filepath.Join(app.FakeDir, d.File)
				if blobFetch(ctx, s.base+"/"+d.File, dst) == nil && blobHave(d.File) {
					say("   ↓ %s — скачан из %s", d.File, s.name)
					got = true
					break
				}
				_ = os.Remove(dst)
			}
			if got {
				r.Downloaded++
				r.Present++
			} else {
				r.Missing++
				r.MissingNames = append(r.MissingNames, d.Name)
				say("   !! %s — не найден ни в одном источнике", d.File)
			}
		}
		if !blobOn(st, d) && refsOn[d.Name] {
			r.Off++
			r.OffNames = append(r.OffNames, d.Name)
			short := usedBy
			if len(short) > 3 {
				short = append(short[:3], fmt.Sprintf("и ещё %d", len(usedBy)-3))
			}
			say("   ! %s выключен, но нужен стратегиям: %s — включите его в карточке «Блобы»", d.Name, strings.Join(short, ", "))
		}
	}
	switch {
	case r.Need == 0:
		say("==> Стратегии блобы не используют — проверять нечего")
	case r.Missing+r.Off+r.NoPath == 0:
		say("==> Всё совпадает: блобов нужно %d, все на месте и включены", r.Need)
	default:
		say("==> Есть проблемы: не найдено файлов %d, выключено %d, без пути к файлу %d (нужно всего %d)",
			r.Missing, r.Off, r.NoPath, r.Need)
	}
	return r
}

// CheckBlobs2 is the job form of the blob check (panel button and install).
func CheckBlobs2(j *app.Job) error {
	checkBlobs2(j.Ctx(), j.Say)
	return nil
}
