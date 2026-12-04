package web

// Skin art-slot declarations — the single source of truth for what art a
// skin has. A skin declares its slots as DATA here (id, label, purpose,
// Steam sources); everything else — the /skin/ server, upload/remove,
// Steam import, style presets and the panel's slot cards — is built from
// this declaration and never enumerates slot names itself (guarded by the
// ast-grep rules in tools/astgrep). Adding a skin with a different slot
// set takes a new entry below and no new code anywhere else.
//
// Slot ids are stable on-disk file stems: user art already lives in
// skins\<skin>\<slot>.<ext>, so ids must never be renamed.

type SkinSlotDecl struct {
	ID         string   // stable slot id = file stem on disk
	Label      string   // подпись карточки слота в панели
	Kind       string   // назначение: background / portrait / logo / header / emblem
	SteamCDN   string   // file name in the official Steam CDN library art; "" = not published there
	SteamCache []string // candidate file names in the local Steam library cache
	Builtin    string   // path under ui/ of the art shipped inside the binary ("" = none); served when the user has no file of his own (1.3.16)
}

type SkinDecl struct {
	ID         string // skin id (directory name under skins\)
	Name       string // display name for messages
	Theme      string // interface style (Settings.Theme) that shows this skin's art; "" = none
	SteamAppID string // Steam app whose library art fills the slots; "" = no Steam source
	Formats    []string
	Slots      []SkinSlotDecl
}

// skinImageFormats — допустимые форматы арта слотов, в порядке пробы при
// поиске файла слота на диске.
var skinImageFormats = []string{".png", ".jpg", ".webp", ".gif"}

var skinDecls = []SkinDecl{
	{
		ID: "ultrakill", Name: "ULTRAKILL", Theme: "ultrakill", SteamAppID: "1229490",
		Formats: skinImageFormats,
		Slots: []SkinSlotDecl{
			{ID: "bg", Label: "Фон", Kind: "background", SteamCDN: "library_hero.jpg", SteamCache: []string{"library_hero.jpg", "library_hero.png"}, Builtin: "art/uk-bg.jpg"},
			{ID: "portrait", Label: "Портрет (боковая панель)", Kind: "portrait", SteamCDN: "library_600x900_2x.jpg", SteamCache: []string{"library_600x900.jpg", "library_600x900_2x.jpg", "library_capsule.jpg"}},
			{ID: "logo", Label: "Логотип", Kind: "logo", SteamCDN: "logo.png", SteamCache: []string{"logo.png"}},
			{ID: "header", Label: "Шапка", Kind: "header", SteamCDN: "header.jpg", SteamCache: []string{"header.jpg", "library_header.jpg"}},
			{ID: "rank_d", Label: "Ранг D", Kind: "emblem"},
			{ID: "rank_c", Label: "Ранг C", Kind: "emblem"},
			{ID: "rank_b", Label: "Ранг B", Kind: "emblem"},
			{ID: "rank_a", Label: "Ранг A", Kind: "emblem"},
			{ID: "rank_s", Label: "Ранг S", Kind: "emblem"},
			{ID: "rank_ss", Label: "Ранг SS", Kind: "emblem"},
			{ID: "rank_sss", Label: "Ранг SSS", Kind: "emblem"},
			{ID: "rank_ultrakill", Label: "Ранг ULTRAKILL", Kind: "emblem"},
		},
	},
}

func skinDecl(id string) (SkinDecl, bool) {
	for _, d := range skinDecls {
		if d.ID == id {
			return d, true
		}
	}
	return SkinDecl{}, false
}

func skinKnown(id string) bool {
	_, ok := skinDecl(id)
	return ok
}

// slotIDs returns the skin's declared slot ids in declaration order
// (the panel renders its slot cards in exactly this order).
func slotIDs(skin string) []string {
	d, ok := skinDecl(skin)
	if !ok {
		return nil
	}
	out := make([]string, len(d.Slots))
	for i, s := range d.Slots {
		out[i] = s.ID
	}
	return out
}

func slotDecl(skin, slot string) (SkinSlotDecl, bool) {
	d, ok := skinDecl(skin)
	if !ok {
		return SkinSlotDecl{}, false
	}
	for _, s := range d.Slots {
		if s.ID == slot {
			return s, true
		}
	}
	return SkinSlotDecl{}, false
}

// skinForTheme maps an interface style to the skin whose art it shows.
// Styles without a declared skin (the Claude styles) are pure CSS and
// return "".
func skinForTheme(theme string) string {
	for _, d := range skinDecls {
		if d.Theme != "" && d.Theme == theme {
			return d.ID
		}
	}
	return ""
}

// builtinThemes are the interface styles that exist without any skin.
var builtinThemes = []string{"auto", "light", "dark"}

// themeKnown reports whether a style name is usable in a preset: a
// built-in style or one declared by a skin.
func themeKnown(theme string) bool {
	for _, t := range builtinThemes {
		if t == theme {
			return true
		}
	}
	return skinForTheme(theme) != ""
}
