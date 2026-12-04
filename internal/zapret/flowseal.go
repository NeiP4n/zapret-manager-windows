package zapret

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

var (
	fsMatchRx = regexp.MustCompile(`^--filter-udp=19294-19344,50000-50100|^--filter-tcp=%GameFilterTCP%|^--filter-udp=%GameFilterUDP%|^--filter-tcp=2053,2083,2087,2096,8443|^--filter-tcp=443 --hostlist="%LISTS%list-google.txt"|^--filter-tcp=80,443 --hostlist="%LISTS%list-general.txt"`)
	fsDropRx  = []string{
		`--hostlist="%LISTS%list-general.txt"`, `--ipset="%LISTS%ipset-all.txt"`, `--hostlist="%LISTS%list-general-user.txt"`,
		`--ipset-exclude="%LISTS%ipset-exclude.txt"`, `--ipset-exclude="%LISTS%ipset-exclude-user.txt"`, `--hostlist-exclude="%LISTS%list-exclude-user.txt"`,
	}
	fsBinRx  = regexp.MustCompile(`"%BIN%([^"]+)"`)
	fsListRx = regexp.MustCompile(`"%LISTS%([^"]+)"`)
	fsNewRx  = regexp.MustCompile(`--new[ \t]\^`)
	fsNumRx  = regexp.MustCompile(`\d+`)
)

// fsAlias maps Flowseal payload names to the files the router (and this port) actually ship.
// Only the ACTIVE_* placeholders are renamed — the router's current conversion keeps every
// other payload name as-is (tls_clienthello_4pda_to.bin stays tls_clienthello_4pda_to.bin).
var fsAlias = map[string]string{
	"ACTIVE_DISCORD_UDP.bin":     "quic_initial_steamcommunity_com.bin",
	"ACTIVE_GAME_UDP.bin":        "quic_initial_4pda_to.bin",
	"tls_clienthello_max_ru.bin": "tls_clienthello_www_onetrust_com.bin",
}

// ParseFlowsealBat converts one general*.bat into a strategy block — a line-for-line port of the
// router's grep/sed pipeline, so both produce the same strategies.
func ParseFlowsealBat(name, bat string) []string {
	var match []string
	for _, l := range strings.Split(strings.ReplaceAll(bat, "\r", ""), "\n") {
		if fsMatchRx.MatchString(l) {
			match = append(match, l)
		}
	}
	if len(match) == 0 {
		return nil
	}
	out := []string{"#" + name}
	for _, l := range match {
		for _, part := range strings.Split(strings.ReplaceAll(l, "--", "\n--"), "\n") {
			part = strings.TrimRight(part, " \t")
			if part == "" {
				continue
			}
			out = append(out, part)
		}
	}
	var res []string
	for _, l := range out {
		drop := false
		for _, d := range fsDropRx {
			if strings.Contains(l, d) {
				drop = true
				break
			}
		}
		if drop {
			continue
		}
		l = strings.ReplaceAll(l, `"%LISTS%list-exclude.txt"`, ExcludeList)
		l = strings.ReplaceAll(l, `"%LISTS%list-google.txt"`, GoogleList)
		l = fsNewRx.ReplaceAllString(l, "--new")
		l = fsBinRx.ReplaceAllStringFunc(l, func(m string) string {
			f := fsBinRx.FindStringSubmatch(m)[1]
			if a, ok := fsAlias[f]; ok {
				f = a
			}
			return FK + f
		})
		l = fsListRx.ReplaceAllString(l, LS+"$1")
		l = strings.ReplaceAll(l, "^!", FK+"tls_clienthello_www_google_com.bin")
		l = strings.ReplaceAll(l, "%GameFilterTCP%", PortsGameTCP)
		l = strings.ReplaceAll(l, "%GameFilterUDP%", PortsGameUDP)
		l = strings.TrimRight(l, " \t")
		if strings.TrimSpace(l) == "" {
			continue
		}
		res = append(res, l)
	}
	return res
}

// flowsealOrder sorts "general", "general (ALT)", "general (ALT2)" … naturally.
func flowsealOrder(a, b string) bool {
	na, nb := fsNumRx.FindString(a), fsNumRx.FindString(b)
	ba, bb := fsNumRx.ReplaceAllString(a, ""), fsNumRx.ReplaceAllString(b, "")
	if ba != bb {
		return ba < bb
	}
	ia, _ := strconv.Atoi(na)
	ib, _ := strconv.Atoi(nb)
	return ia < ib
}

// fsRefreshFakes are the payloads the router refreshes from a new archive even
// when a file already exists (FLOWSEAL_FAKES); any other payload is installed
// only when missing.
var fsRefreshFakes = map[string]bool{
	"stun2.bin": true, "quic_initial_4pda_to.bin": true, "quic_initial_5ka_ru.bin": true,
	"quic_initial_lemana_pro.bin": true, "quic_initial_rutube_ru.bin": true,
	"quic_initial_steam_chat_com.bin": true, "quic_initial_steamcommunity_com.bin": true,
	"quic_initial_steamstatic_com.bin": true, "quic_initial_tencent_com.bin": true,
	"tls_clienthello_4pda_to.bin": true, "tls_clienthello_5ka_ru.bin": true,
	"tls_clienthello_awswaf_com.bin": true, "tls_clienthello_max_ru.bin": true,
	"tls_clienthello_sochi_park.bin": true, "tls_clienthello_steam_chat_com.bin": true,
	"tls_clienthello_steamstatic_com.bin": true, "tls_clienthello_teamspeak_com.bin": true,
	"tls_clienthello_www_sferum_ru.bin": true, "tls_clienthello_www_google_com_2.bin": true,
	"quic_initial_www_google_com_2.bin": true, "quic_initial_www_google_com_3.bin": true,
	"tls_clienthello_www_google_com_3.bin": true,
}

// zipIntact verifies an archive the way the router's `unzip -tq` does: every
// entry must read to the end (archive/zip checks the CRC at EOF).
func zipIntact(path string) bool {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer zr.Close()
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return false
		}
		_, err = io.Copy(io.Discard, rc)
		rc.Close()
		if err != nil {
			return false
		}
	}
	return true
}

// DownloadFlowseal fetches the Flowseal strategies archive — primarily the one
// shipped inside the original's repo (files/Flowseal_str.zip, flat layout),
// with the Flowseal repo zip as fallback (nested layout, bin/ payloads) —
// verifies it, parses its .bat strategies and installs every payload it ships
// into files/fake (do_flowseal_download + do_add_fake_flow).
func DownloadFlowseal(j *app.Job) error {
	ctx := j.Ctx()
	j.Say("==> Скачиваем список стратегий Flowseal")
	zp := filepath.Join(app.TmpDir, "flowseal.zip")
	ok := false
	for _, u := range []string{FlowsealZipMain, FlowsealZipAlt, FlowsealZip} {
		if err := app.Download(ctx, u, zp, 3, j); err == nil && zipIntact(zp) {
			ok = true
			break
		}
	}
	if !ok {
		if app.Exists(flowsealFile()) {
			j.Say("   · Остался прежний список Flowseal — его стратегии можно выбирать")
		}
		return fmt.Errorf("не удалось скачать архив — проверьте соединение с GitHub")
	}
	defer app.Remove(zp)
	zr, err := zip.OpenReader(zp)
	if err != nil {
		return fmt.Errorf("архив повреждён: %v", err)
	}
	defer zr.Close()
	if fi, err := os.Stat(zp); err == nil {
		j.Say("   ✓ Архив скачан и проверен: %d КБ", fi.Size()/1024)
	}
	// The current archive is flat (.bat/.bin at the root); the repo archive nests
	// everything under zapret-discord-youtube-main/ with payloads in bin/.
	prefix := ""
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "zapret-discord-youtube-main/") {
			prefix = "zapret-discord-youtube-main/"
			break
		}
	}
	j.Say("==> Разбираем .bat-стратегии")
	type bat struct{ name, text string }
	var bats []bat
	fakes := 0
	for _, f := range zr.File {
		rel := strings.TrimPrefix(f.Name, prefix)
		base := path.Base(rel)
		dir := path.Dir(rel)
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(rc, 4<<20))
		rc.Close()
		switch {
		case dir != "bin" && strings.HasPrefix(base, "general") && strings.HasSuffix(base, ".bat") && base != "general (ALT5).bat":
			bats = append(bats, bat{strings.TrimSuffix(base, ".bat"), string(data)})
		case (dir == "bin" || dir == ".") && strings.HasSuffix(base, ".bin") && !strings.HasPrefix(base, "ACTIVE_"):
			dst := filepath.Join(app.FakeDir, base)
			switch cur, err := os.ReadFile(dst); {
			case err != nil:
				_ = app.WriteFileAtomic(dst, data)
				fakes++
			case fsRefreshFakes[base] && !bytes.Equal(cur, data):
				_ = app.WriteFileAtomic(dst, data)
				fakes++
			}
			if a, ok := fsAlias[base]; ok && !app.Exists(filepath.Join(app.FakeDir, a)) {
				_ = app.WriteFileAtomic(filepath.Join(app.FakeDir, a), data)
				fakes++
			}
		}
	}
	sort.Slice(bats, func(a, b int) bool { return flowsealOrder(bats[a].name, bats[b].name) })
	var out []string
	for _, b := range bats {
		if blk := ParseFlowsealBat(b.name, b.text); blk != nil {
			out = append(out, blk...)
		}
	}
	if len(out) == 0 {
		return fmt.Errorf("в архиве не найдено ни одной стратегии")
	}
	if err := app.WriteText(flowsealFile(), Join(out)+"\n"); err != nil {
		return err
	}
	if fakes > 0 {
		j.Say("   ✓ Добавлено fake-файлов: %d", fakes)
	}
	j.Say("==> Готово, стратегий: %d", len(FlowsealList()))
	return nil
}
