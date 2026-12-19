package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Style presets (1.2.0): named snapshots of the panel's appearance — the
// interface style (Settings.Theme) plus every art file of that style's
// skin — stored inside the app under state\style_presets. Everything under
// state\ rides along in .zmb settings backups (П11), so presets survive a
// settings restore like any other configuration. The live skin art itself
// stays in skins\ (user-supplied images, not settings).

type stylePresetManifest struct {
	Name            string            `json:"name"`
	Theme           string            `json:"theme"`
	Palette         app.ThemePalette  `json:"palette,omitempty"`
	MediaFile       string            `json:"media_file,omitempty"`
	StartupSnapshot bool              `json:"startup_snapshot,omitempty"` // false only for legacy profiles
	StartupFile     string            `json:"startup_file,omitempty"`     // validated startup.<ext>; empty is an explicit reset
	Skin            string            `json:"skin,omitempty"`
	Created         int64             `json:"created"`
	Files           map[string]string `json:"files,omitempty"` // slot -> file name inside the preset dir
}

type stylePresetState struct {
	Active   string `json:"active,omitempty"`
	Revision uint64 `json:"revision,omitempty"`
}

func stylePresetsDir() string { return app.P("state", "style_presets") }

func activeStylePreset() string {
	st, _ := readAppearanceState()
	return st.Active
}

// Used by existing fixture helpers as well as manual changes.
func setActiveStylePreset(name string) error {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	return commitAppearance(nil, name, "", nil)
}

func clearActiveStylePreset() error { return setActiveStylePreset("") }

var presetTranslit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "h", 'ц': "c", 'ч': "ch", 'ш': "sh", 'щ': "sch",
	'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

// presetSlug turns a display name into a safe directory name. The slug is
// only a storage key — the display name lives in the manifest.
func presetSlug(name string) string {
	var b strings.Builder
	lastDash := true // trims leading dashes
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		var s string
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			s = string(r)
		default:
			s = presetTranslit[r]
		}
		if s == "" {
			if t, ok := presetTranslit[r]; ok && t == "" {
				continue // ъ/ь vanish without a dash
			}
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
			continue
		}
		b.WriteString(s)
		lastDash = false
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 48 {
		out = strings.Trim(out[:48], "-")
	}
	return out
}

func validPresetName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("укажите имя профиля стиля")
	}
	if len([]rune(name)) > 40 {
		return "", fmt.Errorf("имя профиля длиннее 40 символов")
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return "", fmt.Errorf("имя профиля содержит недопустимые символы")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("имя профиля содержит недопустимые символы")
		}
	}
	if presetSlug(name) == "" || !validPresetSlug(presetSlug(name)) {
		return "", fmt.Errorf("имя профиля должно содержать буквы или цифры")
	}
	return name, nil
}

func validPresetSlug(slug string) bool {
	if slug == "" || slug != presetSlug(slug) {
		return false
	}
	switch slug {
	case "con", "prn", "aux", "nul", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
		return false
	}
	return true
}

// listStylePresets reads every preset manifest on disk, oldest first.
// Broken entries are skipped — one corrupt preset must not break the card.
func listStylePresets() []stylePresetManifest {
	ents, err := os.ReadDir(stylePresetsDir())
	if err != nil {
		return nil
	}
	var out []stylePresetManifest
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if m, err := readPresetManifest(filepath.Join(stylePresetsDir(), e.Name())); err == nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Created != out[j].Created {
			return out[i].Created < out[j].Created
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func stylePresetFileCount(m stylePresetManifest) int {
	count := len(m.Files)
	if m.MediaFile != "" {
		count++
	}
	if m.StartupFile != "" {
		count++
	}
	return count
}

func presetStartupExtension(name string) string {
	for _, ext := range startupImageExtensions {
		if name == "startup."+ext {
			return ext
		}
	}
	return ""
}

func validatePresetStartup(name string, data []byte) error {
	ext := presetStartupExtension(name)
	if ext == "" || len(data) == 0 || len(data) > 5<<20 || appearanceMediaExt(data) != ext {
		return fmt.Errorf("повреждён или недопустим файл стартовых обоев профиля")
	}
	return nil
}

// decodePresetManifest validates ownership, names, extensions and all
// slot references before a preset can enter the apply/restore path.
func decodePresetManifest(slug string, b []byte) (stylePresetManifest, error) {
	var m stylePresetManifest
	if err := strictJSON(b, &m); err != nil {
		return m, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return m, err
	}
	for k, v := range fields {
		if string(bytes.TrimSpace(v)) == "null" {
			return m, fmt.Errorf("нулевое поле манифеста: %s", k)
		}
	}
	name, err := validPresetName(m.Name)
	if err != nil || name != m.Name || presetSlug(name) != slug || !validPresetSlug(slug) || !themeKnown(m.Theme) || m.Skin != skinForTheme(m.Theme) || m.Created < 0 {
		return m, fmt.Errorf("битый манифест профиля: %s", slug)
	}
	for slot, fn := range m.Files {
		if _, err := canonicalSlotFile(m.Skin, slot, fn); err != nil {
			return m, err
		}
	}
	if err := validateThemePalette(m.Palette); err != nil {
		return m, err
	}
	if m.MediaFile != "" && m.MediaFile != "background.png" && m.MediaFile != "background.jpg" && m.MediaFile != "background.gif" && m.MediaFile != "background.webp" && m.MediaFile != "background.mp4" && m.MediaFile != "background.webm" {
		return m, fmt.Errorf("неверный файл фона в профиле")
	}
	if m.MediaFile != "" && m.Palette.Media == "" {
		return m, fmt.Errorf("файл фона не связан с оформлением профиля")
	}
	if m.Palette.Media != "" && m.MediaFile != "background."+m.Palette.Media {
		return m, fmt.Errorf("в профиле отсутствует файл фонового оформления")
	}
	if m.StartupFile != "" && (!m.StartupSnapshot || presetStartupExtension(m.StartupFile) == "") {
		return m, fmt.Errorf("неверный файл стартовых обоев в профиле")
	}
	return m, nil
}

func readPresetManifest(dir string) (stylePresetManifest, error) {
	if err := safePresetDir(dir); err != nil {
		return stylePresetManifest{}, err
	}
	b, err := regularFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return stylePresetManifest{}, err
	}
	return decodePresetManifest(filepath.Base(dir), b)
}

// findStylePreset locates a preset by its display name (case-insensitive).
func findStylePreset(name string) (stylePresetManifest, string, error) {
	for _, m := range listStylePresets() {
		if strings.EqualFold(m.Name, strings.TrimSpace(name)) {
			return m, filepath.Join(stylePresetsDir(), presetSlug(m.Name)), nil
		}
	}
	return stylePresetManifest{}, "", fmt.Errorf("профиль стиля «%s» не найден", strings.TrimSpace(name))
}

// saveStylePreset snapshots the current appearance under name.
func saveStylePreset(rawName string) (stylePresetManifest, error) {
	return saveStylePresetExpected(rawName, "")
}

func saveStylePresetExpected(rawName, expected string) (stylePresetManifest, error) {
	return saveStylePresetExpectedMode(rawName, expected, false)
}

func saveStylePresetExpectedMode(rawName, expected string, overwrite bool) (stylePresetManifest, error) {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return stylePresetManifest{}, err
	}
	name, err := validPresetName(rawName)
	if err != nil {
		return stylePresetManifest{}, err
	}
	var existingDir string
	for _, preset := range listStylePresets() {
		if strings.EqualFold(preset.Name, name) {
			existingDir = filepath.Join(stylePresetsDir(), presetSlug(preset.Name))
			break
		}
	}
	if existingDir != "" && !overwrite {
		return stylePresetManifest{}, fmt.Errorf("профиль стиля «%s» уже есть — удалите его или выберите другое имя", name)
	}
	theme := app.S().Theme
	m := stylePresetManifest{Name: name, Theme: theme, Palette: app.S().ThemePalette, Skin: skinForTheme(theme), Created: time.Now().Unix(), Files: map[string]string{}}
	if !themeKnown(theme) {
		return stylePresetManifest{}, fmt.Errorf("неизвестная тема")
	}
	dir := filepath.Join(stylePresetsDir(), presetSlug(name))
	if existingDir != "" {
		dir = existingDir
	}
	if existingDir == "" {
		if fi, err := os.Lstat(dir); err == nil {
			if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
				return stylePresetManifest{}, fmt.Errorf("недопустимый каталог профиля")
			}
			ents, err := os.ReadDir(dir)
			if err != nil || len(ents) != 0 {
				return stylePresetManifest{}, fmt.Errorf("профиль с похожим именем уже есть или недоступен")
			}
		} else if !os.IsNotExist(err) {
			return stylePresetManifest{}, err
		}
	}
	var changes []app.FileChange
	for _, slot := range slotIDs(m.Skin) {
		src := slotFile(m.Skin, slot)
		if src == "" {
			continue
		}
		b, err := regularFile(src)
		if err != nil {
			return stylePresetManifest{}, err
		}
		fn, err := canonicalSlotFile(m.Skin, slot, filepath.Base(src))
		if err != nil {
			return stylePresetManifest{}, err
		}
		if err := validateSlotImage(fn, b); err != nil {
			return stylePresetManifest{}, err
		}
		changes = append(changes, app.FileChange{Path: filepath.Join(dir, fn), Data: b})
		m.Files[slot] = fn
	}
	if m.Palette.Media != "" {
		fn := "background." + m.Palette.Media
		b, err := regularFile(app.P("state", "appearance", fn))
		if err != nil {
			return stylePresetManifest{}, fmt.Errorf("не удалось прочитать фоновый файл: %w", err)
		}
		m.MediaFile = fn
		changes = append(changes, app.FileChange{Path: filepath.Join(dir, fn), Data: b})
	}
	m.StartupSnapshot = true
	if ext := startupImageExtension(); ext != "" {
		fn := "startup." + ext
		data, err := regularFile(startupImagePath(ext))
		if err != nil {
			return stylePresetManifest{}, err
		}
		if err := validatePresetStartup(fn, data); err != nil {
			return stylePresetManifest{}, err
		}
		m.StartupFile = fn
		changes = append(changes, app.FileChange{Path: filepath.Join(dir, fn), Data: data})
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return stylePresetManifest{}, err
	}
	changes = append(changes, app.FileChange{Path: filepath.Join(dir, "manifest.json"), Data: b})
	if existingDir != "" {
		keep := make(map[string]bool, len(changes))
		for _, change := range changes {
			if !change.Remove {
				keep[filepath.Clean(change.Path)] = true
			}
		}
		entries, err := os.ReadDir(existingDir)
		if err != nil {
			return stylePresetManifest{}, err
		}
		for _, entry := range entries {
			path := filepath.Join(existingDir, entry.Name())
			if keep[filepath.Clean(path)] {
				continue
			}
			info, err := os.Lstat(path)
			if err != nil {
				return stylePresetManifest{}, err
			}
			if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
				return stylePresetManifest{}, fmt.Errorf("необычный файл в профиле: %s", entry.Name())
			}
			changes = append(changes, app.FileChange{Path: path, Remove: true})
		}
	}
	if err := commitAppearance(changes, name, "", nil); err != nil {
		return stylePresetManifest{}, err
	}
	return m, nil
}

func applyStylePreset(name string) error { return applyStylePresetExpected(name, "") }

func applyStylePresetExpected(name, expected string) error {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return err
	}
	m, dir, err := findStylePreset(name)
	if err != nil {
		return err
	}
	var changes []app.FileChange
	// Read and validate ALL source art before changing any live slot.
	for _, slot := range slotIDs(m.Skin) {
		fn := m.Files[slot]
		var b []byte
		if fn != "" {
			fn, err = canonicalSlotFile(m.Skin, slot, fn)
			if err != nil {
				return err
			}
			b, err = regularFile(filepath.Join(dir, fn))
			if err != nil {
				return fmt.Errorf("файл картинки профиля повреждён: %w", err)
			}
		}
		c, err := slotChanges(m.Skin, slot, fn, b)
		if err != nil {
			return err
		}
		changes = append(changes, c...)
	}
	mediaDir := app.P("state", "appearance")
	for _, ext := range []string{"png", "jpg", "gif", "webp", "mp4", "webm"} {
		if ext != m.Palette.Media {
			changes = append(changes, app.FileChange{Path: filepath.Join(mediaDir, "background."+ext), Remove: true})
		}
	}
	if m.MediaFile != "" {
		b, err := regularFile(filepath.Join(dir, m.MediaFile))
		if err != nil {
			return fmt.Errorf("фоновый файл профиля повреждён: %w", err)
		}
		changes = append(changes, app.FileChange{Path: filepath.Join(mediaDir, m.MediaFile), Data: b})
	}
	if m.StartupSnapshot {
		var data []byte
		if m.StartupFile != "" {
			data, err = regularFile(filepath.Join(dir, m.StartupFile))
			if err != nil {
				return err
			}
			if err = validatePresetStartup(m.StartupFile, data); err != nil {
				return err
			}
		}
		want := presetStartupExtension(m.StartupFile)
		for _, ext := range startupImageExtensions {
			path := startupImagePath(ext)
			if ext == want {
				changes = append(changes, app.FileChange{Path: path, Data: data})
			} else {
				changes = append(changes, app.FileChange{Path: path, Remove: true})
			}
		}
	}
	return commitAppearancePalette(changes, m.Name, m.Theme, &m.Palette, nil)
}

// Overridable only for deterministic tests; production uses secure native
// directory-handle deletion and propagates cleanup errors to rollback.
var removePresetDirectory = app.RemoveAppearanceDir

func deleteStylePreset(name string) error { return deleteStylePresetExpected(name, "") }

func deleteStylePresetExpected(name, expected string) error {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return err
	}
	m, dir, err := findStylePreset(name)
	if err != nil {
		return err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var changes []app.FileChange
	for _, e := range ents {
		// No recursive removal: preflight every entry and reject unsafe
		// directories/symlinks before the first deletion.
		if !e.Type().IsRegular() {
			return fmt.Errorf("необычный файл в профиле: %s", e.Name())
		}
		changes = append(changes, app.FileChange{Path: filepath.Join(dir, e.Name()), Remove: true})
	}
	st, err := readAppearanceState()
	if err != nil {
		return err
	}
	if strings.EqualFold(st.Active, m.Name) {
		st.Active = ""
	}
	return commitAppearance(changes, st.Active, "", func() error { return removePresetDirectory(dir) })
}

func registerStylePresets() {
	reg("style_preset_list", func(ctx context.Context, a Args) (any, error) {
		app.AppearanceMu.Lock()
		defer app.AppearanceMu.Unlock()
		st, err := readAppearanceState()
		if err != nil {
			return nil, err
		}
		active := st.Active
		items := []M{}
		for _, m := range listStylePresets() {
			items = append(items, M{"name": m.Name, "theme": m.Theme, "skin": m.Skin, "palette": m.Palette,
				"created": m.Created, "files": stylePresetFileCount(m), "active": strings.EqualFold(m.Name, active),
				"startup_snapshot": m.StartupSnapshot, "startup_wallpaper": presetStartupExtension(m.StartupFile)})
		}
		snapshot, err := currentAppearanceLocked()
		if err != nil {
			return nil, err
		}
		return M{"items": items, "active": active, "revision": st.Revision, "appearance": appearanceMap(snapshot)}, nil
	})
	reg("style_preset_save", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		m, err := saveStylePresetExpectedMode(a.S("name"), expected, a.B("overwrite"))
		if err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"name": m.Name, "theme": m.Theme, "files": stylePresetFileCount(m), "appearance": snap,
			"startup_snapshot": m.StartupSnapshot, "startup_wallpaper": presetStartupExtension(m.StartupFile)}, nil
	})
	reg("style_preset_apply", func(ctx context.Context, a Args) (any, error) {
		name := a.S("name")
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		return job(ctx, "style_preset_apply", "Применение профиля стиля", func(j *app.Job) error {
			appearanceWorkerBarrier("style_preset_apply")
			j.Say("==> Применяем профиль стиля «%s»", name)
			if err := applyStylePresetExpected(name, expected); err != nil {
				return markAppearanceJobConflict(j, err)
			}
			j.Say("   ✓ Профиль «%s» применён", name)
			return nil
		})
	})
	reg("style_preset_delete", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		if err := deleteStylePresetExpected(a.S("name"), expected); err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"appearance": snap}, nil
	})
}
