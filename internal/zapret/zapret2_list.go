package zapret

import (
	"fmt"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------------- Zapret2 strategy list editor (router: 5.093) ----------------
//
// The router keeps Zapret2 strategies as named UCI sections with an enabled
// flag and an order; the port's strategy2.txt is a flat profile list, so the
// editor works on profiles: a profile is a run of argument lines ending with
// the line that carries --new (the last profile may have none). Comment and
// blank lines belong to the prelude of the next profile (or to a raw tail at
// the end of the file) and are carried verbatim — a structured save that
// changes nothing reproduces the file byte for byte, and lines the editor
// does not model survive it (goldfish round-trip requirement). A profile is
// disabled by commenting its argument lines out with '#', which is exactly
// how build2Args already skips them.

type z2Profile struct {
	pre   []string // comment/blank lines before the profile, verbatim
	lines []string // argument lines, verbatim; commented out when disabled
}

type z2Item struct {
	prof *z2Profile // nil = raw tail (trailing comments/blanks)
	raw  []string
}

// z2LineKind classifies a body line: 0 = blank or genuine comment,
// 1 = argument line, 2 = commented-out argument line ("#--…") — a line of
// a disabled profile. Genuine comments in strategy bodies are markers and
// notes ("#v1", "# примечание"), never "#--", so the two never collide.
func z2LineKind(l string) int {
	t := strings.TrimSpace(l)
	switch {
	case t == "":
		return 0
	case strings.HasPrefix(t, "#--"):
		return 2
	case strings.HasPrefix(t, "#"):
		return 0
	default:
		return 1
	}
}

func parse2Body(text string) []z2Item {
	text = strings.ReplaceAll(text, "\r", "")
	var items []z2Item
	var pending []string
	var cur *z2Profile
	flush := func() {
		if cur != nil {
			items = append(items, z2Item{prof: cur})
			cur = nil
		}
	}
	for _, l := range strings.Split(text, "\n") {
		if z2LineKind(l) == 0 {
			if cur != nil {
				cur.lines = append(cur.lines, l) // comment inside a profile: kept verbatim
			} else {
				pending = append(pending, l)
			}
			continue
		}
		if cur == nil {
			cur = &z2Profile{pre: pending}
			pending = nil
		}
		cur.lines = append(cur.lines, l)
		for _, f := range strings.Fields(l) {
			if f == "--new" {
				flush()
				break
			}
		}
	}
	flush()
	if len(pending) > 0 {
		items = append(items, z2Item{raw: pending})
	}
	return items
}

func (p *z2Profile) on() bool {
	for _, l := range p.lines {
		if z2LineKind(l) == 1 {
			return true
		}
	}
	return false
}

// setOn toggles a profile. Disabling prefixes every argument line with '#';
// enabling strips one '#' from lines the disabling (or a hand edit in the
// same style) put there — a '# comment' line is never touched.
func (p *z2Profile) setOn(on bool) {
	for i, l := range p.lines {
		switch z2LineKind(l) {
		case 1: // active argument line
			if !on {
				p.lines[i] = "#" + l
			}
		case 2: // commented-out argument line
			if on {
				p.lines[i] = strings.TrimPrefix(l, "#")
			}
		}
	}
}

// code returns the profile's active argument text (no comments).
func (p *z2Profile) code() string {
	var out []string
	for _, l := range p.lines {
		if z2LineKind(l) == 1 {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func serialize2Body(items []z2Item) string {
	var lines []string
	for _, it := range items {
		if it.prof == nil {
			lines = append(lines, it.raw...)
			continue
		}
		lines = append(lines, it.prof.pre...)
		lines = append(lines, it.prof.lines...)
	}
	// The file always ends with exactly one newline (SetOpt2's convention).
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
}

func profiles2(items []z2Item) []*z2Profile {
	var out []*z2Profile
	for _, it := range items {
		if it.prof != nil {
			out = append(out, it.prof)
		}
	}
	return out
}

// prof2Label derives a display name from the profile itself: its L7
// protocols, payloads and ports (the port's profiles carry no names).
func prof2Label(p *z2Profile) string {
	var l7, pl, ports []string
	seen := map[string]bool{}
	add := func(dst *[]string, v string) {
		if v != "" && !seen[v] {
			seen[v] = true
			*dst = append(*dst, v)
		}
	}
	for _, f := range strings.Fields(p.code()) {
		switch {
		case strings.HasPrefix(f, "--filter-l7="):
			add(&l7, f[len("--filter-l7="):])
		case strings.HasPrefix(f, "--payload="):
			add(&pl, f[len("--payload="):])
		case strings.HasPrefix(f, "--filter-tcp="):
			add(&ports, "tcp "+f[len("--filter-tcp="):])
		case strings.HasPrefix(f, "--filter-udp="):
			add(&ports, "udp "+f[len("--filter-udp="):])
		}
	}
	var parts []string
	if len(l7) > 0 {
		parts = append(parts, strings.Join(l7, ","))
	} else if len(pl) > 0 {
		parts = append(parts, strings.Join(pl, ","))
	}
	if len(ports) > 0 {
		parts = append(parts, strings.Join(ports, " · "))
	}
	if len(parts) == 0 {
		c := p.code()
		if len(c) > 44 {
			c = c[:44] + "…"
		}
		return c
	}
	return strings.Join(parts, " · ")
}

type Z2ProfInfo struct {
	I     int    `json:"i"`
	On    bool   `json:"on"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

type Z2ListInfo struct {
	Items   []Z2ProfInfo `json:"items"`
	Total   int          `json:"total"`
	Enabled int          `json:"enabled"`
	Backup  bool         `json:"backup"`
}

func List2Get() Z2ListInfo {
	profs := profiles2(parse2Body(Opt2Get()))
	li := Z2ListInfo{Backup: app.Exists(body2BakPath())}
	for i, p := range profs {
		on := p.on()
		li.Items = append(li.Items, Z2ProfInfo{I: i, On: on, Label: prof2Label(p), Text: p.code()})
		if on {
			li.Enabled++
		}
	}
	li.Total = len(profs)
	return li
}

func body2BakPath() string { return body2Path() + ".bak" }

// backup2Body snapshots the current strategy2 body for rollback.
func backup2Body() {
	if cur := app.ReadText(body2Path()); strings.TrimSpace(cur) != "" {
		_ = app.WriteText(body2BakPath(), cur)
	}
}

// apply2Body writes a new strategy2 body with backup and, like the router,
// returns the previous config when winws2 fails to start with the new one.
func apply2Body(content string) error {
	if !strings.Contains(content, "--") {
		return fmt.Errorf("в стратегии нет ни одного параметра --…")
	}
	backup2Body()
	old := app.ReadText(body2Path())
	if err := app.WriteText(body2Path(), content); err != nil {
		return err
	}
	if err := Restart2(); err != nil {
		_ = app.WriteText(body2Path(), old)
		_ = Restart2()
		return fmt.Errorf("%v — возвращена предыдущая стратегия", err)
	}
	return nil
}

// List2Set applies the editor's order and enabled flags. items is the full
// profile list in the new order; every current profile must appear once.
func List2Set(items []Z2ProfInfo) error {
	parsed := parse2Body(Opt2Get())
	profs := profiles2(parsed)
	if len(items) != len(profs) {
		return fmt.Errorf("список стратегий изменился — перечитайте его")
	}
	seen := make([]bool, len(profs))
	var order []*z2Profile
	for _, it := range items {
		if it.I < 0 || it.I >= len(profs) || seen[it.I] {
			return fmt.Errorf("список стратегий изменился — перечитайте его")
		}
		seen[it.I] = true
		p := profs[it.I]
		p.setOn(it.On)
		order = append(order, p)
	}
	// Profiles keep their slots in the item list; only their contents move,
	// so preludes and the raw tail stay where they were.
	k := 0
	for i := range parsed {
		if parsed[i].prof != nil {
			parsed[i].prof = order[k]
			k++
		}
	}
	return apply2Body(serialize2Body(parsed))
}

// List2Default restores the built-in strategy set (router: «Восстановить файл»).
func List2Default() error {
	return apply2Body(strings.Join(default2Opt, "\n") + "\n")
}

// Config2Rollback restores the body saved by the last structured write and
// makes the current one the new backup, so a rollback can be undone.
func Config2Rollback() error {
	bak := app.ReadText(body2BakPath())
	if strings.TrimSpace(bak) == "" {
		return fmt.Errorf("нет сохранённой предыдущей версии стратегии")
	}
	cur := app.ReadText(body2Path())
	if err := app.WriteText(body2Path(), bak); err != nil {
		return err
	}
	_ = app.WriteText(body2BakPath(), cur)
	if err := Restart2(); err != nil {
		_ = app.WriteText(body2Path(), cur)
		_ = app.WriteText(body2BakPath(), bak)
		_ = Restart2()
		return fmt.Errorf("%v — откат не применён", err)
	}
	return nil
}
