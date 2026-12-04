package zapret

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Downloadable strategy lists for the main (v) and Discord (Dv) strategies —
// the router's StrV/StrDiscord, fetched by _str_fetch into state/str. The port
// stores them next to the YouTube/gVideo lists; StrategyV/StrategyDv read the
// bodies from them and fall back to the baked tables in data.go when a list is
// missing or no longer carries the number (offline / migration safety).

// normalizeStrList applies the router's _str_fetch cleanup and sanity checks:
// trim every line, drop empty ones; the result must contain at least one block
// marker and one option line, must not be an HTML page and must not contain a
// single quote (the router stores the lists inside a quoted UCI option).
func normalizeStrList(raw string) (string, error) {
	var out []string
	hash, opt := false, false
	for _, l := range strings.Split(strings.ReplaceAll(raw, "\r", ""), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "#") {
			hash = true
		}
		if strings.HasPrefix(l, "--") {
			opt = true
		}
		out = append(out, l)
	}
	low := strings.ToLower(raw)
	if !hash || !opt || strings.Contains(low, "<!doctype") || strings.Contains(low, "<html") ||
		strings.Contains(raw, "'") {
		return "", fmt.Errorf("файл скачался неполным или битым")
	}
	return strings.Join(out, "\n") + "\n", nil
}

// strIDs lists the strategy numbers of one family ("v" / "Dv") in a list text.
func strIDs(text, prefix string) []int {
	var out []int
	for _, name := range blockNames(text) {
		if strings.HasPrefix(name, prefix) {
			if n := atoi(strings.TrimPrefix(name, prefix)); n > 0 {
				out = append(out, n)
			}
		}
	}
	sort.Ints(out)
	return out
}

func bakedIDs(m map[int][]string) []int {
	out := make([]int, 0, len(m))
	for n := range m {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// VIds returns the main strategy numbers the panel offers: from the downloaded
// StrV list when one is present, the baked v1..v10 otherwise (router: _str_ids).
func VIds() []int {
	if ids := strIDs(app.ReadText(vFile()), "v"); len(ids) > 0 {
		return ids
	}
	return bakedIDs(vStrategies)
}

// DvIds is VIds for the Discord strategies (StrDiscord / baked Dv1..Dv17).
func DvIds() []int {
	if ids := strIDs(app.ReadText(dvFile()), "Dv"); len(ids) > 0 {
		return ids
	}
	return bakedIDs(dvStrategies)
}

// VList returns the available main strategy names ("v1".."v10").
func VList() []string {
	var out []string
	for _, n := range VIds() {
		out = append(out, fmt.Sprintf("v%d", n))
	}
	return out
}

// DvList returns the available Discord strategy names ("Dv1".."Dv17").
func DvList() []string {
	var out []string
	for _, n := range DvIds() {
		out = append(out, fmt.Sprintf("Dv%d", n))
	}
	return out
}

// vKnown reports whether the number resolves to a body at all: via the
// downloaded list or via the baked fallback.
func vKnown(n int) bool {
	return len(findBlock(app.ReadText(vFile()), fmt.Sprintf("v%d", n))) > 0 || vStrategies[n] != nil
}

// dvKnown is vKnown for Discord strategies.
func dvKnown(n int) bool {
	return len(findBlock(app.ReadText(dvFile()), fmt.Sprintf("Dv%d", n))) > 1 || dvStrategies[n] != nil
}

// VRangeLabel is the human "v1–v10" caption, built from the actual list.
func VRangeLabel() string {
	ids := VIds()
	if len(ids) == 0 {
		return "v"
	}
	if len(ids) == 1 {
		return fmt.Sprintf("v%d", ids[0])
	}
	return fmt.Sprintf("v%d–v%d", ids[0], ids[len(ids)-1])
}

// StrListInfo is one downloadable strategy list as the System page labels
// it (П12): how many strategies it currently offers and when the local copy
// was downloaded (At = 0 — no local copy, the baked fallback set is in use).
type StrListInfo struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	At    int64  `json:"at"`
}

// ListsInfo labels every downloadable strategy list (v, Discord, YouTube,
// gVideo, Flowseal) from the files actually on disk.
func ListsInfo() []StrListInfo {
	info := func(name, file string, count int) StrListInfo {
		li := StrListInfo{Name: name, Count: count}
		if fi, err := os.Stat(file); err == nil {
			li.At = fi.ModTime().Unix()
		}
		return li
	}
	return []StrListInfo{
		info("Стратегии v (StrV)", vFile(), len(VList())),
		info("Стратегии Discord (StrDiscord)", dvFile(), len(DvList())),
		info("Стратегии YouTube (StrYoutube)", youtubeFile(), len(YoutubeList())),
		info("Стратегии gVideo (StrGVideo)", gvideoFile(), len(GVideoList())),
		info("Стратегии Flowseal", flowsealFile(), len(FlowsealList())),
		info("Стратегии Flowseal 2.0 (Zapret2)", flowseal2File(), len(Flowseal2List())),
	}
}

// DownloadV fetches the StrV strategy list (router: _str_fetch StrV, part of
// do_str_refresh). A download that fails the sanity checks leaves the previous
// list untouched.
func DownloadV(ctx context.Context, j *app.Job) error {
	if j != nil {
		j.Say("==> Скачиваем список стратегий v")
	}
	t, err := app.FetchText(ctx, VStrURL, 30*time.Second)
	if err != nil {
		return fmt.Errorf("ошибка скачивания: %v", err)
	}
	t, err = normalizeStrList(t)
	if err != nil {
		return fmt.Errorf("файл StrV %v", err)
	}
	if err := app.WriteText(vFile(), NormalizePaths(t)); err != nil {
		return err
	}
	if j != nil {
		j.Say("==> Готово, стратегий: %d", len(VList()))
	}
	return nil
}

// DownloadDv fetches the StrDiscord strategy list (router: _str_fetch StrDiscord).
func DownloadDv(ctx context.Context, j *app.Job) error {
	if j != nil {
		j.Say("==> Скачиваем список стратегий Discord")
	}
	t, err := app.FetchText(ctx, DvStrURL, 30*time.Second)
	if err != nil {
		return fmt.Errorf("ошибка скачивания: %v", err)
	}
	t, err = normalizeStrList(t)
	if err != nil {
		return fmt.Errorf("файл StrDiscord %v", err)
	}
	if err := app.WriteText(dvFile(), NormalizePaths(t)); err != nil {
		return err
	}
	if j != nil {
		j.Say("==> Готово, стратегий: %d", len(DvList()))
	}
	return nil
}
