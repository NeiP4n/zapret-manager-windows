package web

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Panel side of the settings backup (П11; the archive itself lives in
// internal/app/backup.go). An uploaded copy is parsed for the diff preview
// and stashed in tmp\ under a random id until the restore call arrives.

type pendEntry struct {
	path string
	at   time.Time
}

const (
	maxPendingBackups = 4
	pendingBackupTTL  = 30 * time.Minute
)

var (
	pendMu sync.Mutex
	pend   = map[string]pendEntry{} // id -> tmp file with the uploaded .zmb
)

// prunePendingLocked drops expired uploads and, past the cap, the
// oldest ones: repeated previews must not fill tmp\ without bound.
// Caller holds pendMu.
func prunePendingLocked(now time.Time) {
	for id, e := range pend {
		if now.Sub(e.at) > pendingBackupTTL {
			_ = app.RemoveAppearanceFile(e.path)
			delete(pend, id)
		}
	}
	for len(pend) >= maxPendingBackups {
		oldest, oldestAt := "", now
		for id, e := range pend {
			if oldest == "" || e.at.Before(oldestAt) {
				oldest, oldestAt = id, e.at
			}
		}
		_ = app.RemoveAppearanceFile(pend[oldest].path)
		delete(pend, oldest)
	}
}

func decodeUpload(data string) ([]byte, error) {
	if strings.HasPrefix(data, "data:") {
		if i := strings.Index(data, ","); i >= 0 {
			data = data[i+1:]
		}
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data))
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать загруженный файл")
	}
	return b, nil
}

// BackupPreview parses a stored copy (by file name) or an uploaded file
// (base64 in data) and returns its manifest plus the diff against the
// current configuration.
func BackupPreview(name, data string) (M, error) {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	var bk *app.Backup
	var err error
	id := ""
	if data != "" {
		raw, derr := decodeUpload(data)
		if derr != nil {
			return nil, derr
		}
		if bk, err = app.ParseBackup(raw); err != nil {
			return nil, err
		}
		if _, _, _, err := validateBackupAppearance(bk); err != nil {
			return nil, err
		}
		rb := make([]byte, 6)
		_, _ = rand.Read(rb)
		id = hex.EncodeToString(rb)
		p := app.P("tmp", "import-"+id+".zmb")
		if err := app.WriteAppearanceFile(p, raw); err != nil {
			return nil, err
		}
		pendMu.Lock()
		prunePendingLocked(time.Now())
		pend[id] = pendEntry{path: p, at: time.Now()}
		pendMu.Unlock()
	} else {
		if bk, err = app.ReadStoredBackup(name); err != nil {
			return nil, err
		}
		if _, _, _, err := validateBackupAppearance(bk); err != nil {
			return nil, err
		}
	}
	snapshot, err := currentAppearanceLocked()
	if err != nil {
		return nil, err
	}
	return M{"id": id, "info": bk.Info, "diff": bk.Diff(), "expected_revision": strconv.FormatUint(snapshot.Revision, 10), "appearance": appearanceMap(snapshot)}, nil
}

func pendingBackup(id string) (*app.Backup, error) {
	pendMu.Lock()
	e, ok := pend[id]
	if ok && time.Since(e.at) > pendingBackupTTL {
		_ = app.RemoveAppearanceFile(e.path)
		delete(pend, id)
		ok = false
	}
	p := e.path
	pendMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("загруженная копия не найдена — загрузите файл ещё раз")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("загруженная копия потеряна — загрузите файл ещё раз")
	}
	return app.ParseBackup(raw)
}

func dropPending(id string) {
	pendMu.Lock()
	if e, ok := pend[id]; ok {
		_ = app.RemoveAppearanceFile(e.path)
		delete(pend, id)
	}
	pendMu.Unlock()
}

// RestoreBackup is the restore job: auto-backup of the current state first
// (a failed auto-backup cancels the restore — nothing is touched), then
// the copy is applied, settings are reloaded and every component is
// re-applied to the restored configuration.
func RestoreBackup(j *app.Job, bk *app.Backup) error { return RestoreBackupExpected(j, bk, "") }

func RestoreBackupExpected(j *app.Job, bk *app.Backup, expected string) error {
	j.Say("==> Сначала сохраняем текущие настройки (автобэкап перед восстановлением)")
	j.Say("==> Восстанавливаем настройки из копии «%s» (от %s)", bk.Info.Name,
		time.Unix(bk.Info.Created, 0).Format("02.01.2006 15:04"))
	if err := bk.RestoreAppearanceChecked(
		func() (map[string][]byte, error) {
			if err := checkExpectedRevisionLocked(expected, false); err != nil {
				return nil, err
			}
			return prepareBackupAppearance(bk)
		},
		appearanceOps,
		func() error {
			j.Say("==> Переприменяем конфигурацию компонентов")
			return requiredBackupReapply(j)
		},
		func() error {
			j.Say("==> Возвращаем прежнюю конфигурацию компонентов")
			return requiredBackupReapply(j)
		},
	); err != nil {
		return err
	}
	app.Event("backup", "Настройки восстановлены из копии «"+bk.Info.Name+"»")
	j.Say("==> Готово. Замечания: туннели AmneziaWG продолжают работать со старыми конфигами — перезапустите нужные вручную; если в копии другой порт панели, перезапустите службу")
	return nil
}

// validateBackupAppearance checks the complete preset namespace, including
// ownership of every archive entry, before an import may touch live data.
func validateBackupAppearance(bk *app.Backup) (map[string]stylePresetManifest, stylePresetState, string, error) {
	const prefix = "state/style_presets/"
	manifests := map[string]stylePresetManifest{}
	var marker stylePresetState
	theme := "dark"
	if !bk.Complete() {
		theme = app.S().Theme
	}
	fail := func(err error) (map[string]stylePresetManifest, stylePresetState, string, error) {
		return nil, marker, "", err
	}
	if data, ok := bk.FileData("state/settings.json"); ok {
		var fields map[string]json.RawMessage
		if err := strictJSON(data, &fields); err != nil {
			return fail(err)
		}
		for k := range fields {
			if (strings.EqualFold(k, "theme") && k != "theme") || (strings.EqualFold(k, "theme_palette") && k != "theme_palette") {
				return fail(fmt.Errorf("неверный регистр поля оформления"))
			}
		}
		if raw, ok := fields["theme"]; ok {
			if string(bytes.TrimSpace(raw)) == "null" {
				return fail(fmt.Errorf("пустая тема в копии"))
			}
			if err := json.Unmarshal(raw, &theme); err != nil {
				return fail(err)
			}
			if theme == "" {
				theme = "dark"
			}
			if !themeKnown(theme) {
				return fail(fmt.Errorf("неизвестная тема в копии"))
			}
		}
		if raw, ok := fields["theme_palette"]; ok {
			var palette app.ThemePalette
			if string(bytes.TrimSpace(raw)) == "null" || json.Unmarshal(raw, &palette) != nil {
				return fail(fmt.Errorf("неверная палитра в копии"))
			}
			if err := validateThemePalette(palette); err != nil {
				return fail(err)
			}
			if palette.Media != "" {
				path := "state/appearance/background." + palette.Media
				media, ok := bk.FileData(path)
				if !ok && !bk.Complete() {
					media, _ = regularFile(app.P(filepath.FromSlash(path)))
				}
				if len(media) == 0 || appearanceMediaExt(media) != palette.Media {
					return fail(fmt.Errorf("нет фонового файла в копии: %s", path))
				}
			}
		}
	}
	if data, ok := bk.FileData("state/style_presets.json"); ok {
		if err := strictJSON(data, &marker); err != nil {
			return fail(err)
		}
		if marker.Active != "" {
			if name, err := validPresetName(marker.Active); err != nil || name != marker.Active {
				return fail(fmt.Errorf("битый активный профиль"))
			}
		}
	}
	for _, p := range bk.Files() {
		lower := strings.ToLower(strings.ToUpper(p))
		if strings.HasPrefix(lower, "state/style_presets.json/") || strings.HasPrefix(lower, "state/settings.json/") || lower == "state/style_presets" || (lower == "state/style_presets.json" && p != lower) || (lower == "state/settings.json" && p != lower) {
			return fail(fmt.Errorf("конфликт пути оформления: %s", p))
		}
		if !strings.HasPrefix(lower, prefix) {
			continue
		}
		if !strings.HasPrefix(p, prefix) {
			return fail(fmt.Errorf("неверный регистр пути профиля: %s", p))
		}
		parts := strings.Split(strings.TrimPrefix(p, prefix), "/")
		if len(parts) != 2 || !validPresetSlug(parts[0]) {
			return fail(fmt.Errorf("неверный путь профиля: %s", p))
		}
		if parts[1] != "manifest.json" {
			continue
		}
		b, _ := bk.FileData(p)
		m, err := decodePresetManifest(parts[0], b)
		if err != nil {
			return fail(err)
		}
		manifests[parts[0]] = m
	}
	owned := map[string]bool{}
	for slug, m := range manifests {
		dir := prefix + slug + "/"
		owned[dir+"manifest.json"] = true
		for slot, fn := range m.Files {
			name, err := canonicalSlotFile(m.Skin, slot, fn)
			if err != nil {
				return fail(err)
			}
			p := dir + name
			b, ok := bk.FileData(p)
			if !ok {
				if bk.Complete() {
					return fail(fmt.Errorf("нет картинки профиля: %s", p))
				}
				// A legacy archive may omit previously present images. Keep
				// the local bytes, but never accept a dangling manifest.
				var err error
				b, err = regularFile(app.P(filepath.FromSlash(p)))
				if err != nil {
					return fail(fmt.Errorf("legacy профиль без картинки %s: %w", p, err))
				}
			}
			if err := validateSlotImage(name, b); err != nil {
				return fail(err)
			}
			if owned[p] {
				return fail(fmt.Errorf("повторное владение файлом: %s", p))
			}
			owned[p] = true
		}
		if m.MediaFile != "" {
			p := dir + m.MediaFile
			data, ok := bk.FileData(p)
			if !ok && !bk.Complete() {
				data, _ = regularFile(app.P(filepath.FromSlash(p)))
			}
			if len(data) == 0 || appearanceMediaExt(data) != m.Palette.Media {
				return fail(fmt.Errorf("нет фонового файла профиля: %s", p))
			}
			if owned[p] {
				return fail(fmt.Errorf("повторное владение файлом: %s", p))
			}
			owned[p] = true
		}
	}
	for slug, m := range manifests {
		if m.StartupFile == "" {
			continue
		}
		p := prefix + slug + "/" + m.StartupFile
		data, ok := bk.FileData(p)
		if !ok && !bk.Complete() {
			data, _ = regularFile(app.P(filepath.FromSlash(p)))
		}
		if err := validatePresetStartup(m.StartupFile, data); err != nil {
			return fail(fmt.Errorf("%s: %w", p, err))
		}
		if owned[p] {
			return fail(fmt.Errorf("повторное владение файлом: %s", p))
		}
		owned[p] = true
	}
	for _, p := range bk.Files() {
		if strings.HasPrefix(p, prefix) && !owned[p] {
			return fail(fmt.Errorf("файл без владельца в профиле: %s", p))
		}
	}
	return manifests, marker, theme, nil
}

func prepareBackupAppearance(bk *app.Backup) (map[string][]byte, error) {
	manifests, marker, theme, err := validateBackupAppearance(bk)
	if err != nil {
		return nil, err
	}
	current, err := readAppearanceState()
	if err != nil {
		return nil, err
	}
	if current.Revision == ^uint64(0) {
		return nil, fmt.Errorf("переполнение ревизии оформления")
	}
	_, hasMarker := bk.FileData("state/style_presets.json")
	if !bk.Complete() && !hasMarker {
		marker.Active = current.Active
		// If the old archive has no appearance data at all (or only
		// unrelated Settings fields), leave the active marker alone.
		if len(manifests) == 0 && theme == app.S().Theme {
			marker.Revision = current.Revision + 1
			b, err := json.MarshalIndent(marker, "", "  ")
			if err != nil {
				return nil, err
			}
			return map[string][]byte{"state/style_presets.json": b}, nil
		}
	}
	// Live user skin art is deliberately not in .zmb (existing contract).
	// Keep the imported marker only if the actual live appearance matches.
	if marker.Active != "" {
		slug := presetSlug(marker.Active)
		m, ok := manifests[slug]
		match := ok && strings.EqualFold(marker.Active, m.Name) && m.Theme == theme
		if match {
			for _, slot := range slotIDs(m.Skin) {
				live := slotFile(m.Skin, slot)
				fn := m.Files[slot]
				if live == "" && fn == "" {
					continue
				}
				if live == "" || fn == "" || filepath.Base(live) != fn {
					match = false
					break
				}
				b, err := regularFile(live)
				want, ok := bk.FileData("state/style_presets/" + slug + "/" + fn)
				if !ok && !bk.Complete() {
					want, err = regularFile(app.P("state", "style_presets", slug, fn))
				}
				if err != nil || !bytes.Equal(b, want) {
					match = false
					break
				}
			}
		}
		if !match {
			marker.Active = ""
		}
	}
	marker.Revision = current.Revision + 1
	b, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"state/style_presets.json": b}, nil
}
