package zapret

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// googlevideo block (#gvideoN) — a separate bypass for googlevideo.com on top of the
// chosen strategy (router: zapret_opt_set gv:N|off, _zo_gv_* in backend.sh). The block
// bodies are not baked in: they come from the downloadable StrGVideo list, exactly like
// the YouTube list. The selected number lives in Settings.GVideo (the router's
// zapret_gv flag file); every strategy rebuild re-syncs the block from it.

var gvideoMarkRx = regexp.MustCompile(`^[ \t]*#[ \t]*gvideo([0-9]+)[ \t]*$`)

// isNumber reports whether s is a non-empty run of digits (router: _zm_re '^[0-9]+$').
func isNumber(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// GVideoIDs returns the strategy numbers available in the downloaded StrGVideo list.
func GVideoIDs() []int {
	var out []int
	for _, name := range blockNames(app.ReadText(gvideoFile())) {
		if strings.HasPrefix(name, "gVideo") {
			if n := atoi(strings.TrimPrefix(name, "gVideo")); n > 0 {
				out = append(out, n)
			}
		}
	}
	return out
}

// GVideoList returns the available strategy names ("gVideo1".."gVideo12").
func GVideoList() []string {
	var out []string
	for _, n := range GVideoIDs() {
		out = append(out, fmt.Sprintf("gVideo%d", n))
	}
	return out
}

func gvideoValid(n int) bool {
	for _, id := range GVideoIDs() {
		if id == n {
			return true
		}
	}
	return false
}

// gvideoBlockLines builds the full block as it stands in the strategy body: the
// lowercase "#gvideoN" marker plus the list body (router: _zo_gv_blk). Nil when the
// number is not in the downloaded list.
func gvideoBlockLines(n int) []string {
	b := findBlock(app.ReadText(gvideoFile()), fmt.Sprintf("gVideo%d", n))
	if len(b) == 0 {
		return nil
	}
	out := []string{fmt.Sprintf("#gvideo%d", n)}
	return append(out, b[1:]...)
}

// gvideoCur returns the number of the #gvideoN block in the body, 0 when absent
// (router: _zo_gv_cur).
func gvideoCur(body []string) int {
	if m := firstMatch(body, gvideoMarkRx); m != nil {
		return atoi(m[1])
	}
	return 0
}

func gvideoCount(body []string) int {
	n := 0
	for _, l := range body {
		if gvideoMarkRx.MatchString(l) {
			n++
		}
	}
	return n
}

// gvideoFirst collects the lines of the first profile at the top of the body,
// skipping a leading #DoH profile and stopping at the user block — the profile the
// router's _zo_gv_first inspects to decide whether the block is already in place.
func gvideoFirst(body []string) []string {
	var out []string
	n, g, dh := 0, false, false
	for _, l := range body {
		if customStartRx.MatchString(l) {
			break
		}
		if n == 0 && !g && dohMarkRx.MatchString(l) {
			dh = true
			continue
		}
		if dh {
			if l == "--new" {
				dh = false
			}
			continue
		}
		if l == "--new" {
			if n > 0 {
				break
			}
			continue
		}
		if gvideoMarkRx.MatchString(l) {
			g = true
			out = append(out, l)
			continue
		}
		if strings.HasPrefix(strings.TrimLeft(l, " \t"), "#") || strings.TrimSpace(l) == "" {
			continue
		}
		out = append(out, l)
		n++
	}
	return out
}

// gvideoPut inserts the block into the body the way the router's _zo_gv_put awk walk
// does: after a leading #DoH profile, before the user block, after leading name
// comments, and before the first real profile line otherwise.
func gvideoPut(body, blk []string) []string {
	var out []string
	dh, put := false, false
	doPut := func() {
		out = append(out, blk...)
		out = append(out, "--new")
		put = true
	}
	for _, l := range body {
		switch {
		case put:
			out = append(out, l)
		case dh:
			out = append(out, l)
			if l == "--new" {
				doPut()
			}
		case customStartRx.MatchString(l):
			out = append(out, blk...)
			out = append(out, "--new")
			out = append(out, l)
			put = true
		case dohMarkRx.MatchString(l):
			dh = true
			out = append(out, l)
		case strings.HasPrefix(strings.TrimLeft(l, " \t"), "#") && !nfqMarkRx.MatchString(l):
			out = append(out, l) // a leading name comment stays above the block
		case strings.TrimSpace(l) == "":
			out = append(out, l)
		default:
			out = append(out, blk...)
			out = append(out, "--new")
			out = append(out, l)
			put = true
		}
	}
	if !put {
		if dh {
			out = append(out, "--new")
		}
		out = append(out, blk...)
	}
	return out
}

// gvideoSync enforces the selected block on a rebuilt body (router: _zo_gv_sync,
// run from zapret_restart before _zo_doh_sync). Off — any #gvideoN profile is
// dropped; on — a block that is already exactly in place is left alone, anything
// else is dropped and re-put; a selection missing from the downloaded list leaves
// the body untouched, as on the router.
func gvideoSync(body []string) []string {
	want := app.S().GVideo
	if want == 0 {
		if gvideoCount(body) == 0 {
			return body // router: _zo_gv_drop returns at once when there is nothing to drop
		}
		out, _ := DropProfiles(body, gvideoMarkRx, nil)
		return out
	}
	blk := gvideoBlockLines(want)
	if blk == nil {
		return body
	}
	if gvideoCount(body) == 1 && Join(gvideoFirst(body)) == Join(blk) {
		return body
	}
	if gvideoCount(body) > 0 {
		body, _ = DropProfiles(body, gvideoMarkRx, nil)
	}
	return gvideoPut(body, blk)
}

// DownloadGVideo fetches the StrGVideo strategy list (router: _str_fetch StrGVideo,
// part of do_str_refresh).
func DownloadGVideo(ctx context.Context, j *app.Job) error {
	if j != nil {
		j.Say("==> Скачиваем список стратегий для googlevideo")
	}
	t, err := app.FetchText(ctx, GVideoStrURL, 30*time.Second)
	if err != nil {
		return fmt.Errorf("ошибка скачивания: %v", err)
	}
	t = NormalizePaths(t)
	if err := app.WriteText(gvideoFile(), t); err != nil {
		return err
	}
	if j != nil {
		j.Say("==> Готово, стратегий: %d", len(GVideoList()))
	}
	return nil
}
