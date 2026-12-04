package web

import (
	"path"
	"strings"
)

// Built-in skin art (1.3.16). Until now every skin image was a user
// file in %ProgramData%\ZapretManager\skins\<skin>\ — uploaded by
// hand or pulled from the user's own Steam — so a clean install had
// NO ULTRAKILL wallpaper at all: only the CSS-drawn scene showed,
// while the author's machine (with the Steam hero art in place)
// looked complete. A slot whose declaration carries a Builtin now
// ships its default art inside the binary (original art drawn for
// this project, ui/art/ — never game assets, per the repo rule) and
// the panel shows it out of the box. A user's own file still wins:
// the builtin is only the fallback when no slot file exists, and
// uploading art replaces the picture exactly as before.

// builtinSlotArt returns the shipped default bytes for a slot.
func builtinSlotArt(skin, slot string) ([]byte, bool) {
	d, ok := slotDecl(skin, slot)
	if !ok || d.Builtin == "" {
		return nil, false
	}
	b, err := uiFS.ReadFile("ui/" + d.Builtin)
	if err != nil || len(b) == 0 {
		return nil, false
	}
	return b, true
}

// slotArtPresent is what skin_list reports and the UI believes: a
// user file OR a shipped builtin both mean "this slot has art".
func slotArtPresent(skin, slot string) bool {
	if slotFile(skin, slot) != "" {
		return true
	}
	_, ok := builtinSlotArt(skin, slot)
	return ok
}

// builtinContentType maps the builtin's extension to its MIME type
// (the set of formats a builtin may ship in is deliberately small).
func builtinContentType(skin, slot string) string {
	d, _ := slotDecl(skin, slot)
	switch strings.ToLower(path.Ext(d.Builtin)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	}
	return "application/octet-stream"
}
