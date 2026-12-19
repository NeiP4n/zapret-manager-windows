package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// All writers call the locked helpers below while holding AppearanceMu.
// Skin is derived from Theme (there is no separate stored Skin field).
// Revision and active marker are a single atomic record.
var appearanceOps app.FileOps // zero in production; failure injection in tests
var appearanceSetTheme = app.SetThemeChecked
var appearanceSetPalette = app.SetThemeAppearanceChecked

// Test-only deterministic barrier, called after an asynchronous request has
// been accepted but before the worker takes AppearanceMu.
var appearanceWorkerBarrier = func(string) {}

// markAppearanceJobConflict preserves the exact server state that caused a
// worker to reject an already-accepted stale request. No mutation follows.
func markAppearanceJobConflict(j *app.Job, err error) error {
	var c *AppearanceConflict
	if errors.As(err, &c) {
		palette, _ := json.Marshal(c.Current.Palette)
		j.SetConflict(map[string]string{
			"revision": strconv.FormatUint(c.Current.Revision, 10),
			"theme":    c.Current.Theme,
			"skin":     c.Current.Skin,
			"active":   c.Current.Active,
			"palette":  string(palette),
		})
	}
	return err
}

// AppearanceConflict is returned before ANY mutation when a browser's
// expectedRevision is absent/stale. Its snapshot is the server authority.
type AppearanceConflict struct {
	Expected string
	Current  app.AppearanceSnapshot
}

func (e *AppearanceConflict) Error() string {
	return fmt.Sprintf("Conflict: expectedRevision=%q; current={revision:%d, theme:%q, skin:%q, active:%q}", e.Expected, e.Current.Revision, e.Current.Theme, e.Current.Skin, e.Current.Active)
}
func appearanceMap(s app.AppearanceSnapshot) M {
	return M{"revision": strconv.FormatUint(s.Revision, 10), "theme": s.Theme, "skin": s.Skin, "active": s.Active, "palette": s.Palette, "media_version": s.MediaVersion}
}
func currentAppearanceLocked() (app.AppearanceSnapshot, error) {
	st, err := readAppearanceState()
	if err != nil {
		return app.AppearanceSnapshot{}, err
	}
	settings := app.S()
	snapshot := app.AppearanceSnapshot{Theme: settings.Theme, Palette: settings.ThemePalette, Skin: skinForTheme(settings.Theme), Active: st.Active, Revision: st.Revision}
	// Palette edits advance the revision but should not restart a playing video.
	switch ext := snapshot.Palette.Media; ext {
	case "png", "jpg", "gif", "webp", "mp4", "webm":
		if info, err := os.Lstat(app.P("state", "appearance", "background."+ext)); err == nil && info.Mode().IsRegular() {
			snapshot.MediaVersion = fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size())
		}
	}
	return snapshot, nil
}
func appearanceSnapshot() (M, error) {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	s, err := currentAppearanceLocked()
	if err != nil {
		return nil, err
	}
	return appearanceMap(s), nil
}
func appearanceRevision() string {
	st, err := readAppearanceState()
	if err != nil {
		return ""
	}
	return strconv.FormatUint(st.Revision, 10)
}
func checkExpectedRevisionLocked(expected string, required bool) error {
	if !required && expected == "" {
		return nil
	} // internal legacy Go helpers only
	cur, err := currentAppearanceLocked()
	if err != nil {
		return err
	}
	parsed, e := strconv.ParseUint(expected, 10, 64)
	if e != nil || parsed != cur.Revision || expected != strconv.FormatUint(cur.Revision, 10) {
		return &AppearanceConflict{Expected: expected, Current: cur}
	}
	return nil
}
func appearancePrecheck(expected string) error {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	return checkExpectedRevisionLocked(expected, true)
}
func appearanceExpected(a Args) string {
	if s := a.S("expectedRevision"); s != "" {
		return s
	}
	return a.S("expected_revision")
}

func appearanceMarkerPath() string { return app.P("state", "style_presets.json") }

func strictJSON(b []byte, out any) error {
	// encoding/json normally accepts duplicate keys (including aliases by
	// case). Reject those before decoding typed data.
	if len(bytes.TrimSpace(b)) == 0 || bytes.TrimSpace(b)[0] != '{' {
		return fmt.Errorf("ожидается объект JSON")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	var walk func() error
	walk = func() error {
		t, err := d.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'):
			keys := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := k.(string)
				if !ok || keys[strings.ToUpper(key)] {
					return fmt.Errorf("повторный или неверный ключ JSON: %v", k)
				}
				keys[strings.ToUpper(key)] = true
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case json.Delim('['):
			for d.More() {
				if err := walk(); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		}
		return nil
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("лишние данные JSON")
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(out)
}

func readAppearanceState() (stylePresetState, error) {
	var st stylePresetState
	b, err := regularFile(appearanceMarkerPath())
	if os.IsNotExist(err) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	err = strictJSON(b, &st)
	return st, err
}

func nextAppearanceState(active string) ([]byte, error) {
	st, err := readAppearanceState()
	if err != nil {
		return nil, err
	}
	if st.Revision == ^uint64(0) {
		return nil, fmt.Errorf("переполнение ревизии оформления")
	}
	st.Active, st.Revision = active, st.Revision+1
	return json.MarshalIndent(st, "", "  ")
}

func commitAppearance(changes []app.FileChange, active, theme string, finish func() error) error {
	return commitAppearancePalette(changes, active, theme, nil, finish)
}

func commitAppearancePalette(changes []app.FileChange, active, theme string, palette *app.ThemePalette, finish func() error) error {
	// Record old logical theme/skin before any file mutation. Theme is
	// committed LAST, so marker failures cannot clobber settings.
	oldTheme := app.S().Theme
	oldState, err := readAppearanceState()
	if err != nil {
		return err
	}
	old := app.S()
	metadata := &app.AppearanceSnapshot{Theme: oldTheme, Palette: old.ThemePalette, Skin: skinForTheme(oldTheme), Active: oldState.Active, Revision: oldState.Revision}
	marker, err := nextAppearanceState(active)
	if err != nil {
		return err
	}
	changes = append(changes, app.FileChange{Path: appearanceMarkerPath(), Data: marker})
	return app.ApplyFileChanges(changes, appearanceOps, func() error {
		if finish != nil {
			if err := finish(); err != nil {
				return err
			}
		}
		if palette != nil {
			return appearanceSetPalette(theme, *palette)
		}
		if theme != "" && theme != oldTheme {
			return appearanceSetTheme(theme)
		}
		return nil
	}, metadata)
}

func setAppearanceExpected(theme string, palette app.ThemePalette, expected string) error {
	if !themeKnown(theme) {
		return fmt.Errorf("неизвестная тема")
	}
	if err := validateThemePalette(palette); err != nil {
		return err
	}
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return err
	}
	return commitAppearancePalette(nil, "", theme, &palette, nil)
}

func validateThemePalette(p app.ThemePalette) error {
	for name, value := range map[string]string{"фон": p.Background, "панели": p.Panel, "боковая панель": p.Sidebar, "текст": p.Text, "вторичный текст": p.Muted, "акцент": p.Accent, "границы": p.Border} {
		if value == "" {
			continue
		}
		if len(value) != 7 || value[0] != '#' {
			return fmt.Errorf("цвет «%s» должен быть в формате #RRGGBB", name)
		}
		for _, c := range value[1:] {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return fmt.Errorf("цвет «%s» должен быть в формате #RRGGBB", name)
			}
		}
	}
	if p.Radius != 0 && (p.Radius < 4 || p.Radius > 24) {
		return fmt.Errorf("скругление должно быть от 4 до 24")
	}
	if p.Backdrop != "" && p.Backdrop != "flat" && p.Backdrop != "glow" && p.Backdrop != "gradient" && p.Backdrop != "media" {
		return fmt.Errorf("неизвестный фон")
	}
	if p.Font != "" && p.Font != "system" && p.Font != "serif" && p.Font != "mono" && p.Font != "custom" {
		return fmt.Errorf("неизвестный шрифт")
	}
	if p.FontSize != 0 && (p.FontSize < 10 || p.FontSize > 24) || p.LineHeight != 0 && (p.LineHeight < 110 || p.LineHeight > 200) || p.LetterSpacing < -2 || p.LetterSpacing > 5 {
		return fmt.Errorf("некорректные параметры шрифта")
	}
	if p.BlockLayout != "" && p.BlockLayout != "adaptive" && p.BlockLayout != "compact" && p.BlockLayout != "stretch" {
		return fmt.Errorf("неизвестный режим блоков")
	}
	if p.SidebarPosition != "" && p.SidebarPosition != "left" && p.SidebarPosition != "right" && p.SidebarPosition != "top" && p.SidebarPosition != "bottom" {
		return fmt.Errorf("неизвестное расположение меню")
	}
	if p.Media != "" && p.Media != "png" && p.Media != "jpg" && p.Media != "gif" && p.Media != "webp" && p.Media != "mp4" && p.Media != "webm" {
		return fmt.Errorf("неизвестный формат фонового файла")
	}
	if p.MediaOpacity < 0 || p.MediaOpacity > 100 {
		return fmt.Errorf("прозрачность фона должна быть от 0 до 100")
	}
	if p.PanelTransparency < 0 || p.PanelTransparency > 80 {
		return fmt.Errorf("прозрачность панелей должна быть от 0 до 80")
	}
	return nil
}

func setAppearanceMediaExpected(data, expected string) error {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return err
	}
	settings := app.S()
	palette := settings.ThemePalette
	var changes []app.FileChange
	mediaDir := app.P("state", "appearance")
	newExt := ""
	if data != "" {
		parts := strings.SplitN(data, ",", 2)
		if len(parts) != 2 || !strings.Contains(parts[0], ";base64") {
			return fmt.Errorf("неверный файл фона")
		}
		b, err := base64.StdEncoding.DecodeString(parts[1])
		if err != nil || len(b) == 0 || len(b) > 5<<20 {
			return fmt.Errorf("фоновый файл должен быть не больше 5 МБ")
		}
		ext := appearanceMediaExt(b)
		if ext == "" {
			return fmt.Errorf("поддерживаются PNG, JPEG, GIF, WebP, MP4 и WebM")
		}
		newExt = ext
		changes = append(changes, app.FileChange{Path: filepath.Join(mediaDir, "background."+ext), Data: b})
	}
	for _, ext := range []string{"png", "jpg", "gif", "webp", "mp4", "webm"} {
		if ext != newExt {
			changes = append(changes, app.FileChange{Path: filepath.Join(mediaDir, "background."+ext), Remove: true})
		}
	}
	palette.Media = newExt
	if newExt != "" {
		palette.Backdrop = "media"
	} else if palette.Backdrop == "media" {
		palette.Backdrop = "flat"
	}
	return commitAppearancePalette(changes, "", settings.Theme, &palette, nil)
}

func appearanceMediaExt(b []byte) string {
	switch {
	case len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n":
		return "png"
	case len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff:
		return "jpg"
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp"
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		return "mp4"
	case len(b) >= 4 && string(b[:4]) == "\x1a\x45\xdf\xa3":
		return "webm"
	default:
		return ""
	}
}

func setAppearanceTheme(theme string) error { return setAppearanceThemeExpected(theme, "") }

func setAppearanceThemeExpected(theme, expected string) error {
	if !themeKnown(theme) {
		return fmt.Errorf("неизвестная тема")
	}
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return err
	}
	return commitAppearance(nil, "", theme, nil)
}

// canonicalSlotFile accepts ONLY the declared slot's own filename with
// a declared extension. Never use filepath.Base to sanitize an untrusted
// manifest path, and never write raw paths from a manifest.
func canonicalSlotFile(skin, slot, name string) (string, error) {
	d, ok := skinDecl(skin)
	if !ok || !slotOK(skin, slot) {
		return "", fmt.Errorf("неизвестный слот %q", slot)
	}
	for _, ext := range d.Formats {
		if name == slot+ext {
			return slot + ext, nil
		}
	}
	return "", fmt.Errorf("неверный файл слота %s: %q", slot, name)
}

func slotChanges(skin, slot, name string, b []byte) ([]app.FileChange, error) {
	d, ok := skinDecl(skin)
	if !ok || !slotOK(skin, slot) {
		return nil, fmt.Errorf("неизвестный слот")
	}
	if name != "" {
		var err error
		name, err = canonicalSlotFile(skin, slot, name)
		if err != nil {
			return nil, err
		}
		if err := validateSlotImage(name, b); err != nil {
			return nil, err
		}
	}
	var changes []app.FileChange
	for _, ext := range d.Formats {
		fn := slot + ext
		p := filepath.Join(skinDir(skin), fn)
		if fn == name {
			continue
		}
		changes = append(changes, app.FileChange{Path: p, Remove: true})
	}
	if name != "" {
		changes = append(changes, app.FileChange{Path: filepath.Join(skinDir(skin), name), Data: b})
	}
	return changes, nil
}

func mutateSlot(skin, slot, name string, b []byte) error {
	return mutateSlotExpected(skin, slot, name, b, "")
}

func mutateSlotExpected(skin, slot, name string, b []byte, expected string) error {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return err
	}
	changes, err := slotChanges(skin, slot, name, b)
	if err != nil {
		return err
	}
	return commitAppearance(changes, "", "", nil)
}

// regularFile prevents a malformed manifest from following a symlink.
func regularFile(p string) ([]byte, error) {
	if err := app.GuardAppearancePath(p); err != nil {
		return nil, err
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("не обычный файл: %s", p)
	}
	if fi.Size() > 6<<20 {
		return nil, fmt.Errorf("файл слишком большой: %s", p)
	}
	return os.ReadFile(p)
}

func safePresetDir(dir string) error {
	for _, p := range []string{app.P("state"), stylePresetsDir(), dir} {
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("недопустимый каталог профиля: %s", p)
		}
	}
	return nil
}
