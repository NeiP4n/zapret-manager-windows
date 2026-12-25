package app

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Settings backup (router 4.15: named .zmb backups, an auto-backup before
// risky actions, a diff preview before restore). A .zmb is a zip holding a
// manifest plus the manager's configuration files: everything under state\
// (settings.json, strategies, module KV state) and the AmneziaWG tunnel
// configs (awg\*.conf). The panel token, the ACL marker and the events
// journal are NOT settings and never enter a backup.
const backupFormat = "zm-backup"

const (
	maxBackupTotal    = 64 << 20
	maxBackupFile     = 16 << 20
	maxBackupFiles    = 2000
	maxBackupManifest = 64 << 10
	keepAutoBackups   = 5
)

type BackupInfo struct {
	File    string `json:"file"`
	Name    string `json:"name"`
	Created int64  `json:"created"`
	Size    int64  `json:"size"`
	Auto    bool   `json:"auto"`
	Reason  string `json:"reason,omitempty"`
	App     string `json:"app"`
	Files   int    `json:"files"`
}

type backupEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type backupManifest struct {
	Format  string        `json:"format"`
	Ver     int           `json:"ver"`
	App     string        `json:"app"`
	Created int64         `json:"created"`
	Name    string        `json:"name"`
	Auto    bool          `json:"auto"`
	Reason  string        `json:"reason,omitempty"`
	Files   int           `json:"files"`
	Entries []backupEntry `json:"entries,omitempty"`
}

type BackupDiff struct {
	Path    string `json:"path"`
	Status  string `json:"status"` // new | changed | same | removed
	CurSize int64  `json:"cur_size"`
	NewSize int64  `json:"new_size"`
}

// Backup is a parsed .zmb archive held in memory.
type Backup struct {
	Info     BackupInfo
	files    map[string][]byte
	complete bool // true only for verified v2; v1 restore is overlay-only
}

// Files returns the archive's entry paths, sorted.
func (b *Backup) Files() []string {
	out := make([]string, 0, len(b.files))
	for p := range b.files {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func backupsDir() string { return P("backups") }

// Complete indicates the archive carries a verified v2 full-membership list.
// Legacy v1 imports are overlays and may not remove omitted files.
func (b *Backup) Complete() bool { return b.complete }

// Only used by deterministic tests to corrupt a newly written backup.
var writeCreatedBackup = func(path string, b []byte) error { return atomicAppearanceWrite(path, b, 0600) }

// backupExcluded reports whether a state\ file stays out of backups:
// the panel token (a credential, and machine-specific), the ACL marker
// and the events journal are not settings.
func backupExcluded(rel string) bool {
	base := strings.ToLower(strings.ToUpper(pathBase(rel)))
	// Atomic-write temps carry unique suffixes (.zmtmp-<hex>,
	// .zmtmp-* downloads, .appearance-*.zmtmp) and may vanish or be
	// locked mid-walk; never archive them.
	return base == "token" || base == ".acl" || base == "events.json" || strings.Contains(base, ".zmtmp")
}

func pathBase(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[i+1:]
	}
	return rel
}

// inBackupScope validates an archive entry path: state\… or awg\*.conf,
// relative, no traversal.
func inBackupScope(rel string) bool {
	if rel == "" || strings.Contains(rel, "\\") || strings.HasPrefix(rel, "/") {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if !backupPathPart(part) {
			return false
		}
	}
	switch {
	case strings.HasPrefix(rel, "state/"):
		return !backupExcluded(rel)
	case strings.HasPrefix(rel, "awg/"):
		return strings.HasSuffix(rel, ".conf") && !strings.Contains(rel[len("awg/"):], "/")
	}
	return false
}

// Windows treats case, trailing dots/spaces, devices and ADS specially.
// Reject these on every platform so archives have identical ownership.
func backupPathPart(part string) bool {
	if part == "" || part == "." || part == ".." || strings.TrimRight(part, ". ") != part || strings.ContainsAny(part, `<>:"|?*`) {
		return false
	}
	for _, r := range part {
		if r < 32 || r == 127 {
			return false
		}
	}
	stem := strings.ToLower(strings.ToUpper(strings.SplitN(part, ".", 2)[0]))
	switch stem {
	case "con", "prn", "aux", "nul", "conin$", "conout$", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9", "com¹", "com²", "com³", "lpt¹", "lpt²", "lpt³":
		return false
	}
	return true
}

// scopedFiles lists the configuration files currently on disk, as
// slash-separated paths relative to Base.
func scopedFiles() []string {
	out, _ := scopedFilesChecked()
	return out
}

func scopedFilesChecked() ([]string, error) {
	var out []string
	root := P("state")
	if _, err := os.Lstat(root); err == nil {
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("символьная ссылка в настройках: %s", p)
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(Base, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if inBackupScope(rel) {
				out = append(out, rel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if fi, err := os.Lstat(P("awg")); err == nil {
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("недопустимый каталог awg")
		}
		ents, err := os.ReadDir(P("awg"))
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".conf") {
				if !e.Type().IsRegular() {
					return nil, fmt.Errorf("не обычный файл awg: %s", e.Name())
				}
				out = append(out, "awg/"+e.Name())
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// CreateBackup packs the current configuration into backups\<…>.zmb.
func CreateBackup(name string, auto bool, reason string) (BackupInfo, error) {
	AppearanceMu.Lock()
	defer AppearanceMu.Unlock()
	return createBackupLocked(name, auto, reason)
}

func createBackupLocked(name string, auto bool, reason string) (BackupInfo, error) {
	name = strings.TrimSpace(name)
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	if name == "" {
		name = "Резервная копия"
	}
	files, err := scopedFilesChecked()
	if err != nil {
		return BackupInfo{}, err
	}
	if len(files) == 0 {
		return BackupInfo{}, fmt.Errorf("нет файлов настроек — сохранять нечего")
	}
	if len(files) > maxBackupFiles {
		return BackupInfo{}, fmt.Errorf("слишком много файлов для резервной копии")
	}
	payloads := make(map[string][]byte, len(files))
	man := backupManifest{Format: backupFormat, Ver: 2, App: Version, Created: time.Now().Unix(), Name: name, Auto: auto, Reason: reason, Files: len(files)}
	var total int64
	for _, rel := range files {
		p := filepath.Join(Base, filepath.FromSlash(rel))
		if err := GuardAppearancePath(p); err != nil {
			return BackupInfo{}, err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return BackupInfo{}, fmt.Errorf("не удалось прочитать %s: %w", rel, err)
		}
		if len(b) > maxBackupFile {
			return BackupInfo{}, fmt.Errorf("файл %s больше %d МБ", rel, maxBackupFile>>20)
		}
		total += int64(len(b))
		if total > maxBackupTotal {
			return BackupInfo{}, fmt.Errorf("настройки больше %d МБ", maxBackupTotal>>20)
		}
		payloads[rel] = b
		man.Entries = append(man.Entries, backupEntry{Path: rel, Size: int64(len(b)), SHA256: shaOf(b)})
	}
	mb, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return BackupInfo{}, err
	}
	if len(mb) > maxBackupManifest {
		return BackupInfo{}, fmt.Errorf("манифест резервной копии больше 64 KiB")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("manifest.json")
	if err != nil {
		return BackupInfo{}, err
	}
	if _, err = w.Write(mb); err != nil {
		return BackupInfo{}, err
	}
	for _, rel := range files {
		w, err = zw.Create(rel)
		if err != nil {
			return BackupInfo{}, err
		}
		if _, err = w.Write(payloads[rel]); err != nil {
			return BackupInfo{}, err
		}
	}
	if err = zw.Close(); err != nil {
		return BackupInfo{}, err
	}
	verified, err := ParseBackup(buf.Bytes())
	if err != nil || !verified.complete {
		return BackupInfo{}, fmt.Errorf("созданная копия не прошла проверку: %v", err)
	}
	if err = appearanceEnsureDir(backupsDir()); err != nil {
		return BackupInfo{}, err
	}
	rb := make([]byte, 3)
	if _, err = rand.Read(rb); err != nil {
		return BackupInfo{}, err
	}
	fname := time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(rb) + ".zmb"
	target := filepath.Join(backupsDir(), fname)
	if err = GuardAppearancePath(target); err != nil {
		return BackupInfo{}, err
	}
	if err = writeCreatedBackup(target, buf.Bytes()); err != nil {
		return BackupInfo{}, err
	}
	stored, readErr := os.ReadFile(target)
	again, parseErr := ParseBackup(stored)
	if readErr != nil || parseErr != nil || again == nil || !again.complete || !bytes.Equal(stored, buf.Bytes()) {
		cleanupErr := appearanceSecureRemove(target)
		if cleanupErr != nil {
			return BackupInfo{}, fmt.Errorf("RecoveryRequired: созданная копия не прошла повторную проверку (%v, %v); повреждённый файл %s нельзя удалить: %v", readErr, parseErr, target, cleanupErr)
		}
		return BackupInfo{}, fmt.Errorf("созданная копия не прошла повторную проверку: read=%v parse=%v", readErr, parseErr)
	}
	return BackupInfo{File: fname, Name: name, Created: man.Created, Size: int64(buf.Len()), Auto: auto, Reason: reason, App: Version, Files: len(files)}, nil
}

// AutoBackup makes a safety copy before a risky action and prunes automatic
// copies to the newest keepAutoBackups (the router keeps 5).
func AutoBackup(reason string) error {
	AppearanceMu.Lock()
	defer AppearanceMu.Unlock()
	return autoBackupLocked(reason)
}

func autoBackupLocked(reason string) error {
	_, err := autoBackupInfoLocked(reason)
	return err
}

// AutoBackupInfo retains the same verified backup and pruning policy while
// exposing this operation's specific archive for a bound undo receipt.
func AutoBackupInfo(reason string) (BackupInfo, error) {
	AppearanceMu.Lock()
	defer AppearanceMu.Unlock()
	return autoBackupInfoLocked(reason)
}
func autoBackupInfoLocked(reason string) (BackupInfo, error) {
	info, err := createBackupLocked("Автобэкап: "+reason, true, reason)
	if err != nil {
		return BackupInfo{}, err
	}
	var autos []BackupInfo
	for _, b := range ListBackups() {
		if b.Auto {
			autos = append(autos, b)
		}
	}
	// ListBackups is newest-first.
	if len(autos) > keepAutoBackups {
		for _, b := range autos[keepAutoBackups:] {
			_ = DeleteBackup(b.File)
		}
	}
	return info, nil
}

// ListBackups returns the stored copies, newest first.
func ListBackups() []BackupInfo {
	ents, err := os.ReadDir(backupsDir())
	if err != nil {
		return nil
	}
	var out []BackupInfo
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".zmb") {
			continue
		}
		full := filepath.Join(backupsDir(), e.Name())
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		bk, err := ParseBackup(data)
		if err != nil {
			continue
		}
		info := bk.Info
		info.File = e.Name()
		if fi, err := e.Info(); err == nil {
			info.Size = fi.Size()
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Created != out[j].Created {
			return out[i].Created > out[j].Created
		}
		return out[i].File > out[j].File
	})
	return out
}

// validBackupFile guards every by-name access to the backups folder.
func validBackupFile(file string) bool {
	return file != "" && filepath.Base(file) == file && strings.HasSuffix(file, ".zmb") &&
		!strings.ContainsAny(file, `/\`)
}

func DeleteBackup(file string) error {
	if !validBackupFile(file) {
		return fmt.Errorf("неверное имя копии")
	}
	if err := GuardAppearancePath(filepath.Join(backupsDir(), file)); err != nil {
		return err
	}
	if err := appearanceSecureRemove(filepath.Join(backupsDir(), file)); err != nil {
		return fmt.Errorf("не удалось удалить копию: %v", err)
	}
	return nil
}

// ExportBackup returns the raw .zmb bytes of a stored copy.
func ExportBackup(file string) ([]byte, error) {
	if !validBackupFile(file) {
		return nil, fmt.Errorf("неверное имя копии")
	}
	if err := GuardAppearancePath(filepath.Join(backupsDir(), file)); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(backupsDir(), file))
	if err != nil {
		return nil, fmt.Errorf("копия не найдена")
	}
	if _, err := ParseBackup(data); err != nil {
		return nil, err
	}
	return data, nil
}

// ReadStoredBackup parses a copy from the backups folder.
func ReadStoredBackup(file string) (*Backup, error) {
	data, err := ExportBackup(file)
	if err != nil {
		return nil, err
	}
	return ParseBackup(data)
}

// ParseBackup validates and unpacks a .zmb archive in memory.
func ParseBackup(data []byte) (*Backup, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("файл не похож на резервную копию (.zmb)")
	}
	bk := &Backup{files: map[string][]byte{}}
	var man backupManifest
	haveMan := false
	var total int64
	paths := map[string]string{}
	dirs := map[string]string{}
	for _, f := range zr.File {
		key := strings.ToUpper(f.Name)
		if _, ok := paths[key]; ok {
			return nil, fmt.Errorf("повторный путь в копии: %s", f.Name)
		}
		if _, ok := dirs[key]; ok {
			return nil, fmt.Errorf("конфликт файла и каталога: %s", f.Name)
		}
		paths[key] = f.Name
		parts := strings.Split(f.Name, "/")
		for n := 1; n < len(parts); n++ {
			dir := strings.Join(parts[:n], "/")
			k := strings.ToUpper(dir)
			if _, ok := paths[k]; ok {
				return nil, fmt.Errorf("конфликт файла и каталога: %s", dir)
			}
			if old, ok := dirs[k]; ok && old != dir {
				return nil, fmt.Errorf("конфликт регистра каталога: %s", dir)
			}
			dirs[k] = dir
		}
		if !f.Mode().IsRegular() {
			return nil, fmt.Errorf("не обычный файл в копии: %s", f.Name)
		}
		if f.Name == "manifest.json" {
			if f.UncompressedSize64 > maxBackupManifest {
				return nil, fmt.Errorf("манифест слишком большой")
			}
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("битый манифест копии")
			}
			mb, err := io.ReadAll(io.LimitReader(rc, maxBackupManifest+1))
			_ = rc.Close()
			if err != nil || len(mb) > maxBackupManifest || json.Unmarshal(mb, &man) != nil {
				return nil, fmt.Errorf("битый манифест копии")
			}
			haveMan = true
			continue
		}
		if !inBackupScope(f.Name) {
			return nil, fmt.Errorf("в копии есть посторонний файл: %s", f.Name)
		}
		if f.UncompressedSize64 > maxBackupFile {
			return nil, fmt.Errorf("файл %s в копии слишком большой", f.Name)
		}
		total += int64(f.UncompressedSize64)
		if total > maxBackupTotal || len(bk.files) >= maxBackupFiles {
			return nil, fmt.Errorf("копия слишком большая")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("не удалось прочитать %s из копии", f.Name)
		}
		content, err := io.ReadAll(io.LimitReader(rc, maxBackupFile+1))
		_ = rc.Close()
		if err != nil || len(content) > maxBackupFile {
			return nil, fmt.Errorf("не удалось прочитать %s из копии", f.Name)
		}
		bk.files[f.Name] = content
	}
	if !haveMan || man.Format != backupFormat {
		return nil, fmt.Errorf("это не копия Zapret Manager (нет манифеста %s)", backupFormat)
	}
	switch man.Ver {
	case 1:
		bk.complete = false // legacy: the manifest cannot prove absence
	case 2:
		if man.Files != len(bk.files) || len(man.Entries) != len(bk.files) {
			return nil, fmt.Errorf("манифест не перечисляет полный набор файлов")
		}
		seen := map[string]bool{}
		for _, entry := range man.Entries {
			if !inBackupScope(entry.Path) || seen[strings.ToUpper(entry.Path)] {
				return nil, fmt.Errorf("повторный или недопустимый путь манифеста: %s", entry.Path)
			}
			seen[strings.ToUpper(entry.Path)] = true
			b, ok := bk.files[entry.Path]
			if !ok || int64(len(b)) != entry.Size || shaOf(b) != entry.SHA256 {
				return nil, fmt.Errorf("неверный состав или SHA-256 файла: %s", entry.Path)
			}
		}
		bk.complete = true
	default:
		return nil, fmt.Errorf("неподдерживаемая версия резервной копии: %d", man.Ver)
	}
	bk.Info = BackupInfo{Name: man.Name, Created: man.Created, Auto: man.Auto,
		Reason: man.Reason, App: man.App, Files: len(bk.files)}
	return bk, nil
}

func shaOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Diff compares the archive with the configuration currently on disk —
// the restore preview (router: предпросмотр различий).
func (b *Backup) Diff() []BackupDiff {
	cur := map[string][]byte{}
	for _, rel := range scopedFiles() {
		if data, err := os.ReadFile(filepath.Join(Base, filepath.FromSlash(rel))); err == nil {
			cur[rel] = data
		}
	}
	seen := map[string]bool{}
	var out []BackupDiff
	for _, rel := range b.Files() {
		seen[rel] = true
		nw := b.files[rel]
		old, ok := cur[rel]
		d := BackupDiff{Path: rel, NewSize: int64(len(nw))}
		switch {
		case !ok:
			d.Status = "new"
		case shaOf(old) == shaOf(nw):
			d.Status = "same"
			d.CurSize = int64(len(old))
		default:
			d.Status = "changed"
			d.CurSize = int64(len(old))
		}
		out = append(out, d)
	}
	for rel, data := range cur {
		if b.complete && !seen[rel] {
			out = append(out, BackupDiff{Path: rel, Status: "removed", CurSize: int64(len(data))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// FileData returns a copy so a preflight validator cannot mutate the archive.
func (b *Backup) FileData(rel string) ([]byte, bool) {
	data, ok := b.files[rel]
	return bytes.Clone(data), ok
}

// Apply writes a parsed archive transactionally. The settings lock prevents
// an unrelated Settings update from being lost during a failed restore.
func (b *Backup) Apply() error {
	AppearanceMu.Lock()
	defer AppearanceMu.Unlock()
	return b.applyLocked(nil, FileOps{})
}

// RestoreAppearance validates and prepares appearance metadata under the same
// lock as every appearance writer. The auto-backup and apply see one state.
// prepare may supply checked replacement entries (e.g. monotonic revision).
func (b *Backup) RestoreAppearance(prepare func() (map[string][]byte, error), ops FileOps) error {
	return b.RestoreAppearanceChecked(prepare, ops, nil, nil)
}

// RestoreAppearanceChecked holds the recovery snapshot through mandatory
// post-restore reapply and, on failure, re-applies the original configuration.
// Both stages are serialized under AppearanceMu.
func (b *Backup) RestoreAppearanceChecked(prepare func() (map[string][]byte, error), ops FileOps, after, compensate func() error) error {
	AppearanceMu.Lock()
	defer AppearanceMu.Unlock()
	extra, err := prepare()
	if err != nil {
		return err
	}
	if err := autoBackupLocked("перед восстановлением"); err != nil {
		return fmt.Errorf("автобэкап не удался (%v) — восстановление отменено, ничего не изменено", err)
	}
	return b.applyLockedWithReapply(extra, ops, after, compensate)
}

func (b *Backup) applyLocked(extra map[string][]byte, ops FileOps) error {
	return b.applyLockedWithReapply(extra, ops, nil, nil)
}

func (b *Backup) applyLockedWithReapply(extra map[string][]byte, ops FileOps, after, compensate func() error) error {
	curFiles, err := scopedFilesChecked()
	if err != nil {
		return err
	}
	incoming := make(map[string][]byte, len(b.files)+len(extra))
	for p, data := range b.files {
		incoming[p] = data
	}
	for p, data := range extra {
		if !inBackupScope(p) {
			return fmt.Errorf("неверный путь восстановления: %s", p)
		}
		incoming[p] = data
	}
	keys := make([]string, 0, len(incoming))
	for p := range incoming {
		keys = append(keys, p)
	}
	sort.Strings(keys)
	var changes []FileChange
	seen := map[string]string{}
	for _, rel := range keys {
		key := strings.ToUpper(rel)
		if old, ok := seen[key]; ok {
			return fmt.Errorf("конфликт путей восстановления: %s / %s", old, rel)
		}
		seen[key] = rel
		changes = append(changes, FileChange{Path: filepath.Join(Base, filepath.FromSlash(rel)), Data: incoming[rel]})
	}
	if b.complete {
		for _, rel := range curFiles {
			if old, ok := seen[strings.ToUpper(rel)]; ok {
				if old != rel {
					return fmt.Errorf("конфликт регистра существующего пути: %s / %s", old, rel)
				}
				continue
			}
			changes = append(changes, FileChange{Path: filepath.Join(Base, filepath.FromSlash(rel)), Remove: true})
		}
	}
	enteredReapply := false
	err = ApplyFileChangesWithRollback(changes, ops, func() error {
		ReloadSettings()
		if after == nil {
			return nil
		}
		enteredReapply = true
		return after()
	}, func() error {
		ReloadSettings()
		if !enteredReapply || compensate == nil {
			return nil
		}
		return compensate()
	}, nil)
	ReloadSettings()
	return err
}
