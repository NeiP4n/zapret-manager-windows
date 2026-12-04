package zapret

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------------- Flowseal 2.0.0 in the Zapret2 contour (1.3.15) ----------------
//
// Flowseal zapret-discord-youtube 2.0.0 rewrote every strategy from winws1
// --dpi-desync to winws2 + Lua, so the 2.0.0 catalog lives in the Zapret2
// contour (strategy2.txt profiles), NOT in the winws contour: the 1.10.4
// Flowseal set there stays untouched (variant A of the integration map —
// TestFlowsealParity/TestRouterParity keep their 1.10.4 reference).
//
// The download is pinned to the 2.0.0 tag archive (map Q1): the main branch
// already changed format once under our feet. Profiles are converted from
// the .bat files at download time; the contour-level pieces of the bats
// (winws2 start line, --wf-*, the blobs/lib/antidpi --lua-init set and the
// %YoutubeWS*% placeholders) are dropped — build2Args supplies its own
// --wf/--lua-init, and Youtube WS is a manager setting (see below).
//
// Blobs: Flowseal profiles reference payloads by their Lua names
// (blob=quic_google, seqovl_pattern=tls_google). Instead of shipping
// blobs.lua (whose relative paths do not see files/fake), blobArgs defines
// every Flowseal name as a --blob from the same files/fake payloads (map R2,
// variant a) — one blob mechanism for the whole contour.

const Flowseal2Zip = "https://github.com/Flowseal/zapret-discord-youtube/archive/refs/tags/2.0.0.zip"

const flowseal2Prefix = "zapret-discord-youtube-2.0.0/"

// Flowseal 2.0.0 list files, delivered into ListsDir by DownloadFlowseal2.
// The exclude list is NOT among them: profiles reference the manager's own
// ExcludeList, which the original repo keeps updated (map: list-exclude).
const (
	FS2GeneralList  = LS + "zapret-hosts-flowseal.txt"
	FS2GoogleList   = LS + "zapret-hosts-flowseal-google.txt"
	FS2Ipset        = LS + "zapret-ipset-flowseal.txt"
	FS2IpsetExclude = LS + "zapret-ipset-flowseal-exclude.txt"
)

func flowseal2File() string { return app.P("state", "flowseal2_strategies.txt") }

// fsBlobFiles is the blobs.lua name→file table of Flowseal 2.0.0.
var fsBlobFiles = map[string]string{
	"ACTIVE_DISCORD":   "ACTIVE_DISCORD_UDP.bin",
	"ACTIVE_GAME":      "ACTIVE_GAME_UDP.bin",
	"quic_4pda":        "quic_initial_4pda_to.bin",
	"quic_5ka":         "quic_initial_5ka_ru.bin",
	"quic_lemana":      "quic_initial_lemana_pro.bin",
	"quic_rutube":      "quic_initial_rutube_ru.bin",
	"quic_steam_chat":  "quic_initial_steam_chat_com.bin",
	"quic_steamcomm":   "quic_initial_steamcommunity_com.bin",
	"quic_steamstatic": "quic_initial_steamstatic_com.bin",
	"quic_tencent":     "quic_initial_tencent_com.bin",
	"quic_google":      "quic_initial_www_google_com.bin",
	"quic_google2":     "quic_initial_www_google_com_2.bin",
	"quic_google3":     "quic_initial_www_google_com_3.bin",
	"stun":             "stun.bin",
	"stun2":            "stun2.bin",
	"tls_4pda":         "tls_clienthello_4pda_to.bin",
	"tls_5ka":          "tls_clienthello_5ka_ru.bin",
	"tls_awswaf":       "tls_clienthello_awswaf_com.bin",
	"tls_onetrust":     "tls_clienthello_max_ru.bin",
	"tls_sochi_park":   "tls_clienthello_sochi_park.bin",
	"tls_steam_chat":   "tls_clienthello_steam_chat_com.bin",
	"tls_steamstatic":  "tls_clienthello_steamstatic_com.bin",
	"tls_teamspeak":    "tls_clienthello_teamspeak_com.bin",
	"tls_google":       "tls_clienthello_www_google_com.bin",
	"tls_google2":      "tls_clienthello_www_google_com_2.bin",
	"tls_google3":      "tls_clienthello_www_google_com_3.bin",
	"tls_sferum":       "tls_clienthello_www_sferum_ru.bin",
}

// fsBlobArgs defines the Flowseal blob names whose payload file is present,
// in name order. Extra --blob definitions are inert for profiles that do
// not reference them.
func fsBlobArgs() []string {
	names := make([]string, 0, len(fsBlobFiles))
	for n := range fsBlobFiles {
		names = append(names, n)
	}
	sort.Strings(names)
	var args []string
	for _, n := range names {
		if f := fsBlobFiles[n]; blobHave(f) {
			args = append(args, "--blob="+n+":@"+filepath.Join(app.FakeDir, f))
		}
	}
	return args
}

// fs2Tokenize splits a bat command tail into tokens, keeping quoted
// substrings ("--name=Discord Voice", @"%LUA%x.lua") in one token.
func fs2Tokenize(s string) []string {
	var out []string
	var cur strings.Builder
	inQ := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == '"':
			inQ = !inQ
			cur.WriteRune(r)
		case (r == ' ' || r == '\t' || r == '\n' || r == '\r') && !inQ:
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// fs2Rewrite maps one raw bat token to its portable strategy2 form.
// ok=false drops the token (contour-level or user-list pieces the manager
// supplies by its own mechanisms).
func fs2Rewrite(tok string) (string, bool) {
	switch {
	case strings.HasPrefix(tok, "--wf-"):
		return "", false // build2Args builds the capture filter from Ports2
	case tok == "%YoutubeWSOptions%" || tok == "%YoutubeWSProfile%":
		return "", false // Youtube WS is a setting, not a bat placeholder
	case strings.HasPrefix(tok, "--lua-init="):
		raw := strings.TrimPrefix(tok, "--lua-init=")
		if !strings.HasPrefix(raw, "@") {
			return tok, true // inline lua code, e.g. --lua-init="zero256=string.rep(...)"
		}
		v := strings.ReplaceAll(strings.Trim(raw[1:], `"`), `\`, "/")
		name := strings.TrimPrefix(path.Base(v), "%LUA%")
		switch name {
		case "quic-upgrade.lua":
			// relative to the winws2 working dir (app.BinZapret2)
			return "--lua-init=@lua/quic-upgrade.lua", true
		}
		return "", false // blobs.lua / zapret-lib / zapret-antidpi are contour-level
	}
	tok = strings.ReplaceAll(tok, "%GameFilterTCP%", PortsGameTCP)
	tok = strings.ReplaceAll(tok, "%GameFilterUDP%", PortsGameUDP)
	// List references: strip the quotes and %LISTS% prefix, then map the
	// file to the manager's portable list path.
	if i := strings.Index(tok, "="); i > 0 {
		v := strings.Trim(tok[i+1:], `"`)
		if strings.HasPrefix(v, "%LISTS%") {
			switch f := strings.TrimPrefix(v, "%LISTS%"); f {
			case "list-general.txt":
				return tok[:i+1] + FS2GeneralList, true
			case "list-google.txt":
				return tok[:i+1] + FS2GoogleList, true
			case "list-general-user.txt":
				return tok[:i+1] + UserList, true
			case "list-exclude.txt":
				return tok[:i+1] + ExcludeList, true
			case "ipset-all.txt":
				return tok[:i+1] + FS2Ipset, true
			case "ipset-exclude.txt":
				return tok[:i+1] + FS2IpsetExclude, true
			default: // list-exclude-user.txt, ipset-exclude-user.txt — no analog
				return "", false
			}
		}
		if strings.HasPrefix(tok, "--name=") {
			// build2Args splits on whitespace and strips quotes: a name
			// with a space would break into a stray argument.
			return "--name=" + strings.ReplaceAll(v, " ", "_"), true
		}
	}
	return tok, true
}

// ParseFlowseal2Bat converts one Flowseal 2.0.0 general*.bat into strategy2
// profile lines: one line per profile, each ending with " --new" (the last
// line's --new is stripped when the block becomes the whole strategy2 body,
// mirroring default2Opt). The first line is the "#<name>" block marker.
func ParseFlowseal2Bat(name, bat string) []string {
	bat = strings.ReplaceAll(bat, "\r", "")
	i := strings.Index(bat, "winws2.exe")
	if i < 0 {
		return nil
	}
	tail := bat[i+len("winws2.exe"):]
	tail = strings.TrimPrefix(tail, `"`) // closing quote of "%BIN%winws2.exe"
	tail = strings.ReplaceAll(tail, "^\n", " ")
	tail = strings.ReplaceAll(tail, "^", " ")
	var profiles [][]string
	var cur []string
	for _, tok := range fs2Tokenize(tail) {
		if tok == "--new" {
			if len(cur) > 0 {
				profiles = append(profiles, cur)
				cur = nil
			}
			continue
		}
		if rw, ok := fs2Rewrite(tok); ok {
			cur = append(cur, rw)
		}
	}
	if len(cur) > 0 {
		profiles = append(profiles, cur)
	}
	if len(profiles) == 0 {
		return nil
	}
	out := []string{"#" + name}
	for _, p := range profiles {
		out = append(out, strings.Join(p, " ")+" --new")
	}
	return out
}

func Flowseal2List() []string { return blockNames(app.ReadText(flowseal2File())) }

// SetFlowseal2 applies one Flowseal 2.0.0 strategy as the Zapret2 strategy.
func SetFlowseal2(name string) error {
	if !Installed2() {
		return fmt.Errorf("Zapret2 не установлен")
	}
	block := findBlock(app.ReadText(flowseal2File()), name)
	if len(block) == 0 {
		return fmt.Errorf("стратегия не найдена — обновите список Flowseal 2.0")
	}
	lines := block[1:]
	if len(lines) == 0 {
		return fmt.Errorf("стратегия пуста")
	}
	lines[len(lines)-1] = strings.TrimSuffix(lines[len(lines)-1], " --new")
	if err := SetOpt2(strings.Join(lines, "\n")); err != nil {
		return err
	}
	app.Update(func(s *app.Settings) { s.Flowseal2Name = name })
	return nil
}

// ---------------- Youtube WS (Flowseal 2.0.0) ----------------
//
// A wssize profile for googlevideo mixed into EVERY Zapret2 strategy by
// build2Args — the Zapret2 analog of the winws gVideo block, not a strategy
// of its own (integration map verdict). Modes mirror service.bat:
// disabled | ws-fake | ws-disorder (2.0.0 default) | ws-disorder2.

func YoutubeWSMode() string {
	switch app.S().YoutubeWS {
	case "off", "ws-fake", "ws-disorder2":
		return app.S().YoutubeWS
	default:
		return "ws-disorder"
	}
}

func SetYoutubeWS(mode string) error {
	switch mode {
	case "off", "ws-fake", "ws-disorder", "ws-disorder2":
	default:
		return fmt.Errorf("неизвестный режим Youtube WS")
	}
	app.Update(func(s *app.Settings) { s.YoutubeWS = mode })
	return Restart2()
}

// youtubeWSReady reports whether the two wssize lua files the mode needs
// have been delivered (DownloadFlowseal2). Without them winws2 would fail
// on --lua-init, so build2Args silently treats the mode as off.
func youtubeWSReady() bool {
	lua := filepath.Join(app.BinZapret2, "lua")
	return app.Exists(filepath.Join(lua, "wssize-compensate.lua")) &&
		app.Exists(filepath.Join(lua, "wssize-retry.lua"))
}

// youtubeWSGlobals returns the global options of the enabled WS mode.
func youtubeWSGlobals(mode string) []string {
	args := []string{"--wf-tcp-empty=1", "--ipcache-hostname=1"}
	if mode == "ws-fake" {
		args = append(args, "--blob=gz:0x00000000")
	}
	return args
}

// youtubeWSProfile is the GooglevideoWS profile line (portable form).
func youtubeWSProfile(mode string) string {
	p := "--name=GooglevideoWS --filter-tcp=443 --hostlist-domains=googlevideo.com" +
		" --payload=all --in-range=-s1 --lua-desync=wssize_first_retry" +
		" --lua-desync=wssize_compensate --in-range=x" +
		" --lua-desync=wssize:wsize=1:scale=1 --payload=tls_client_hello"
	switch mode {
	case "ws-fake":
		p += " --lua-desync=fake:blob=gz:tcp_seq=-10000:tcp_ack=-66000:ip_id=zero:repeats=5" +
			" --lua-desync=multidisorder:pos=1,midsld:ip_id=zero"
	case "ws-disorder2":
		p += " --lua-desync=multidisorder:pos=1,sld+2,midsld+2,endhost-3:ip_id=zero"
	default: // ws-disorder
		p += " --lua-desync=multidisorder:pos=1,midsld-1:ip_id=zero"
	}
	return p + " --new"
}

// DownloadFlowseal2 fetches the pinned Flowseal 2.0.0 tag archive, converts
// its strategies into the Zapret2 catalog (state/flowseal2_strategies.txt)
// and installs the payloads it ships: all fake .bin files (including the
// ACTIVE_* ones the Zapret2 contour references by name), the list files
// (the full ipset comes from ipset-all.txt.backup — ipset-all.txt itself
// is an 18-byte "ipset off" stub and is NEVER installed) and the extra lua
// files (quic-upgrade, wssize-*) into bin/zapret2/lua. zapret-lib.lua and
// zapret-antidpi.lua are NOT overwritten: the contour runs the bol-van
// zapret2 v1.0.8 pin (integration map R1).
func DownloadFlowseal2(j *app.Job) error {
	ctx := j.Ctx()
	j.Say("==> Скачиваем Flowseal 2.0.0 (тег, не main)")
	zp := filepath.Join(app.TmpDir, "flowseal2.zip")
	if err := app.Download(ctx, Flowseal2Zip, zp, 3, j); err != nil || !zipIntact(zp) {
		if app.Exists(flowseal2File()) {
			j.Say("   · Остался прежний список Flowseal 2.0 — его стратегии можно выбирать")
		}
		return fmt.Errorf("не удалось скачать архив Flowseal 2.0.0 — проверьте соединение с GitHub")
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
	j.Say("==> Разбираем .bat-стратегии 2.0.0")
	type bat struct{ name, text string }
	var bats []bat
	fakes, listsN, luaN := 0, 0, 0
	for _, f := range zr.File {
		rel := strings.TrimPrefix(f.Name, flowseal2Prefix)
		if rel == f.Name && !strings.HasPrefix(f.Name, "general") {
			continue
		}
		base := path.Base(rel)
		dir := path.Dir(rel)
		rc, err := f.Open()
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(rc, 8<<20))
		rc.Close()
		switch {
		case dir == "." && strings.HasPrefix(base, "general") && strings.HasSuffix(base, ".bat"):
			bats = append(bats, bat{strings.TrimSuffix(base, ".bat"), string(data)})
		case dir == "bin" && strings.HasSuffix(base, ".bin"):
			dst := filepath.Join(app.FakeDir, base)
			switch cur, err := os.ReadFile(dst); {
			case err != nil:
				_ = app.WriteFileAtomic(dst, data)
				fakes++
			case fsRefreshFakes[base] && string(cur) != string(data):
				_ = app.WriteFileAtomic(dst, data)
				fakes++
			}
		case dir == "lists":
			var dst string
			switch base {
			case "list-general.txt":
				dst = ListPath(FS2GeneralList)
			case "list-google.txt":
				dst = ListPath(FS2GoogleList)
			case "ipset-all.txt.backup": // the full ipset; ipset-all.txt is a stub
				dst = ListPath(FS2Ipset)
			case "ipset-exclude.txt":
				dst = ListPath(FS2IpsetExclude)
			}
			if dst != "" {
				_ = os.MkdirAll(app.ListsDir, 0o755)
				if err := app.WriteFileAtomic(dst, data); err == nil {
					listsN++
				}
			}
		case dir == "lua":
			switch base {
			case "quic-upgrade.lua", "wssize-compensate.lua", "wssize-retry.lua":
				dst := filepath.Join(app.BinZapret2, "lua", base)
				_ = os.MkdirAll(filepath.Dir(dst), 0o755)
				if err := app.WriteFileAtomic(dst, data); err == nil {
					luaN++
				}
			}
		}
	}
	sort.Slice(bats, func(a, b int) bool { return flowsealOrder(bats[a].name, bats[b].name) })
	var out []string
	for _, b := range bats {
		if blk := ParseFlowseal2Bat(b.name, b.text); blk != nil {
			out = append(out, blk...)
		}
	}
	if len(out) == 0 {
		return fmt.Errorf("в архиве не найдено ни одной стратегии")
	}
	if err := app.WriteText(flowseal2File(), Join(out)+"\n"); err != nil {
		return err
	}
	j.Say("   ✓ Fake-файлов: %d, списков: %d, lua: %d", fakes, listsN, luaN)
	j.Say("==> Готово, стратегий Flowseal 2.0: %d", len(Flowseal2List()))
	return nil
}
