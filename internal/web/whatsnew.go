package web

import (
	"context"
	"encoding/xml"
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// «Что нового» (router 3.44): after the panel updates itself, the first
// panel open shows the release notes once. The port ships no CHANGELOG and
// the project rules forbid the GitHub API, so the notes are taken from the
// repo's public releases Atom feed (a plain feed, not the API).

type wnState struct {
	Seen     string `json:"seen"`      // last version whose notes were acknowledged
	From     string `json:"from"`      // version before the update (set by MarkUpdated)
	To       string `json:"to"`        // version after the update (set by MarkUpdated)
	Notes    string `json:"notes"`     // cached notes
	NotesFor string `json:"notes_for"` // version the cached notes belong to
}

var wnKV = app.NewKV("whatsnew")

func loadWN() wnState {
	var st wnState
	wnKV.Load(&st)
	return st
}

func saveWN(st wnState) { _ = wnKV.Save(st) }

// MarkUpdated remembers a version jump at self-update time, before the
// service restarts into the new version.
func MarkUpdated(from, to string) {
	st := loadWN()
	st.From, st.To = from, to
	st.Notes, st.NotesFor = "", ""
	saveWN(st)
}

type atomFeed struct {
	Entries []struct {
		Title   string `xml:"title"`
		Content string `xml:"content"`
	} `xml:"entry"`
}

var (
	brRx    = regexp.MustCompile(`(?i)<br\s*/?>`)
	blockRx = regexp.MustCompile(`(?i)</(p|li|h[1-6]|pre|blockquote|tr)>`)
	tagRx   = regexp.MustCompile(`<[^>]*>`)
)

// htmlToText flattens release-notes HTML into readable plain text.
func htmlToText(s string) string {
	s = brRx.ReplaceAllString(s, "\n")
	s = blockRx.ReplaceAllString(s, "\n")
	s = tagRx.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l != "" || (len(lines) > 0 && lines[len(lines)-1] != "") {
			lines = append(lines, l)
		}
	}
	out := strings.TrimSpace(strings.Join(lines, "\n"))
	if r := []rune(out); len(r) > 6000 {
		out = string(r[:6000]) + "…"
	}
	return out
}

// parseAtomNotes extracts the plain-text notes for version from a
// releases.atom document. Pure — covered by tests.
func parseAtomNotes(data []byte, version string) string {
	var feed atomFeed
	if err := xml.Unmarshal(data, &feed); err != nil {
		return ""
	}
	for _, e := range feed.Entries {
		if t := strings.TrimSpace(e.Title); t == version || t == "v"+version {
			return htmlToText(e.Content)
		}
	}
	return ""
}

// WhatsNew reports whether the «Что нового» window should be shown and,
// if so, the version jump and the notes (fetched once and cached).
func WhatsNew() M {
	st := loadWN()
	if st.Seen == "" {
		st.Seen = app.Version // first run: nothing to announce
		saveWN(st)
		return M{"show": false}
	}
	if st.Seen == app.Version && st.To != app.Version {
		return M{"show": false}
	}
	from := st.From
	if from == "" {
		from = st.Seen
	}
	if st.NotesFor != app.Version {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		data, err := app.Fetch(ctx, app.GHMain+"/"+SelfRepo+"/releases.atom", 15*time.Second)
		cancel()
		notes := ""
		if err == nil {
			notes = parseAtomNotes(data, app.Version)
		}
		st.Notes, st.NotesFor = notes, app.Version
		saveWN(st)
	}
	return M{"show": true, "from": from, "to": app.Version, "notes": st.Notes,
		"url": app.GHMain + "/" + SelfRepo + "/releases/tag/v" + app.Version}
}

// WhatsNewAck marks the current version's notes as seen.
func WhatsNewAck() {
	st := loadWN()
	st.Seen = app.Version
	st.From, st.To = "", ""
	saveWN(st)
}
