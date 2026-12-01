package web

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/sysinfo"
)

// Style presets (1.2.0): named snapshots of the panel's appearance — the
// interface style (Settings.Theme) plus every art file of that style's
// skin — stored inside the app under state\style_presets. Everything under
// state\ rides along in .zmb settings backups (П11), so presets survive a
// settings restore like any other configuration. The live skin art itself
// stays in skins\ (user-supplied images, not settings).

type stylePresetManifest struct {
	Name    string            `json:"name"`
	Theme   string            `json:"theme"`
	Skin    string            `json:"skin,omitempty"`
	Created int64             `json:"created"`
	Files   map[string]string `json:"files,omitempty"` // slot -> file name inside the preset dir
}

type stylePresetState struct {
	Active string `json:"active,omitempty"` // last applied/saved preset; cleared on manual appearance changes
}

var stylePresetKV = app.NewKV("style_presets")

func stylePresetsDir() string { return app.P("state", "style_presets") }

func activeStylePreset() string {
	var st stylePresetState
	stylePresetKV.Load(&st)
	return st.Active
}

func setActiveStylePreset(name string) {
	_ = stylePresetKV.Save(stylePresetState{Active: name})
}

// clearActiveStylePreset drops the "current preset" mark after a manual
// appearance change (theme switch, art upload/remove/import): the look no
// longer matches any saved snapshot exactly.
func clearActiveStylePreset() {
	if activeStylePreset() != "" {
		_ = stylePresetKV.Save(stylePresetState{})
	}
}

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
	if presetSlug(name) == "" {
		return "", fmt.Errorf("имя профиля должно содержать буквы или цифры")
	}
	return name, nil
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

func readPresetManifest(dir string) (stylePresetManifest, error) {
	var m stylePresetManifest
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	if m.Name == "" {
		return m, fmt.Errorf("битый манифест пресета")
	}
	return m, nil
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
	name, err := validPresetName(rawName)
	if err != nil {
		return stylePresetManifest{}, err
	}
	if _, _, err := findStylePreset(name); err == nil {
		return stylePresetManifest{}, fmt.Errorf("профиль стиля «%s» уже есть — удалите его или выберите другое имя", name)
	}
	theme := app.S().Theme
	m := stylePresetManifest{Name: name, Theme: theme, Skin: skinForTheme(theme), Created: time.Now().Unix(), Files: map[string]string{}}
	dir := filepath.Join(stylePresetsDir(), presetSlug(name))
	if app.Exists(dir) {
		return stylePresetManifest{}, fmt.Errorf("профиль с похожим именем уже есть — выберите другое имя")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return stylePresetManifest{}, err
	}
	fail := func(err error) (stylePresetManifest, error) {
		_ = os.RemoveAll(dir)
		return stylePresetManifest{}, err
	}
	if m.Skin != "" {
		for _, slot := range slotIDs(m.Skin) {
			src := slotFile(m.Skin, slot)
			if src == "" {
				continue
			}
			b, err := os.ReadFile(src)
			if err != nil {
				return fail(err)
			}
			fn := filepath.Base(src)
			if err := app.WriteFileAtomic(filepath.Join(dir, fn), b); err != nil {
				return fail(err)
			}
			m.Files[slot] = fn
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := app.WriteFileAtomic(filepath.Join(dir, "manifest.json"), b); err != nil {
		return fail(err)
	}
	setActiveStylePreset(name)
	return m, nil
}

// applyStylePreset restores a snapshot: the skin's art slots are made to
// match the preset exactly (slots absent from the preset are cleared) and
// the interface style is switched. Runs inside a job (it rewrites files).
func applyStylePreset(name string) error {
	m, dir, err := findStylePreset(name)
	if err != nil {
		return err
	}
	if !themeKnown(m.Theme) {
		return fmt.Errorf("в профиле записан неизвестный стиль интерфейса: %s", m.Theme)
	}
	if m.Skin != "" {
		if !skinKnown(m.Skin) {
			return fmt.Errorf("в профиле записан неизвестный скин: %s", m.Skin)
		}
		for _, slot := range slotIDs(m.Skin) {
			old := slotFile(m.Skin, slot)
			fn := m.Files[slot]
			if fn == "" {
				if old != "" {
					_ = os.Remove(old)
				}
				continue
			}
			b, err := os.ReadFile(filepath.Join(dir, filepath.Base(fn)))
			if err != nil {
				return fmt.Errorf("файл картинки профиля повреждён: %v", err)
			}
			if old != "" {
				_ = os.Remove(old)
			}
			if err := app.WriteFileAtomic(filepath.Join(skinDir(m.Skin), fn), b); err != nil {
				return err
			}
		}
	}
	sysinfo.SetTheme(m.Theme)
	setActiveStylePreset(m.Name)
	return nil
}

func deleteStylePreset(name string) error {
	m, dir, err := findStylePreset(name)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if strings.EqualFold(activeStylePreset(), m.Name) {
		setActiveStylePreset("")
	}
	return nil
}

func registerStylePresets() {
	reg("style_preset_list", func(ctx context.Context, a Args) (any, error) {
		active := activeStylePreset()
		items := []M{}
		for _, m := range listStylePresets() {
			items = append(items, M{"name": m.Name, "theme": m.Theme, "skin": m.Skin,
				"created": m.Created, "files": len(m.Files), "active": strings.EqualFold(m.Name, active)})
		}
		return M{"items": items, "active": active}, nil
	})
	reg("style_preset_save", func(ctx context.Context, a Args) (any, error) {
		m, err := saveStylePreset(a.S("name"))
		if err != nil {
			return nil, err
		}
		return M{"name": m.Name, "theme": m.Theme, "files": len(m.Files)}, nil
	})
	reg("style_preset_apply", func(ctx context.Context, a Args) (any, error) {
		m, _, err := findStylePreset(a.S("name"))
		if err != nil {
			return nil, err
		}
		return job("style_preset_apply", "Применение профиля стиля", func(j *app.Job) error {
			j.Say("==> Применяем профиль стиля «%s»", m.Name)
			if err := applyStylePreset(m.Name); err != nil {
				return err
			}
			j.Say("   ✓ Стиль «%s», картинок восстановлено: %d", m.Theme, len(m.Files))
			return nil
		})
	})
	reg("style_preset_delete", func(ctx context.Context, a Args) (any, error) {
		return nil, deleteStylePreset(a.S("name"))
	})
}
