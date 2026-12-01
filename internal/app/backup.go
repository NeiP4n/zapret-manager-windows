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
	maxBackupTotal  = 64 << 20
	maxBackupFile   = 16 << 20
	maxBackupFiles  = 2000
	keepAutoBackups = 5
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

type backupManifest struct {
	Format  string `json:"format"`
	Ver     int    `json:"ver"`
	App     string `json:"app"`
	Created int64  `json:"created"`
	Name    string `json:"name"`
	Auto    bool   `json:"auto"`
	Reason  string `json:"reason,omitempty"`
	Files   int    `json:"files"`
}

type BackupDiff struct {
	Path    string `json:"path"`
	Status  string `json:"status"` // new | changed | same | removed
	CurSize int64  `json:"cur_size"`
	NewSize int64  `json:"new_size"`
}

// Backup is a parsed .zmb archive held in memory.
type Backup struct {
	Info  BackupInfo
	files map[string][]byte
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

// backupExcluded reports whether a state\ file stays out of backups:
// the panel token (a credential, and machine-specific), the ACL marker
// and the events journal are not settings.
func backupExcluded(rel string) bool {
	base := pathBase(rel)
	return base == "token" || base == ".acl" || base == "events.json" || strings.HasSuffix(base, ".zmtmp")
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
		if part == ".." || part == "" {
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

// scopedFiles lists the configuration files currently on disk, as
// slash-separated paths relative to Base.
func scopedFiles() []string {
	var out []string
	root := StateDir
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(Base, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if inBackupScope(rel) {
			out = append(out, rel)
		}
		return nil
	})
	if ents, err := os.ReadDir(P("awg")); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".conf") {
				out = append(out, "awg/"+e.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}

// CreateBackup packs the current configuration into backups\<…>.zmb.
func CreateBackup(name string, auto bool, reason string) (BackupInfo, error) {
	name = strings.TrimSpace(name)
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	if name == "" {
		name = "Резервная копия"
	}
	files := scopedFiles()
	if len(files) == 0 {
		return BackupInfo{}, fmt.Errorf("нет файлов настроек — сохранять нечего")
	}
	man := backupManifest{Format: backupFormat, Ver: 1, App: Version, Created: time.Now().Unix(),
		Name: name, Auto: auto, Reason: reason, Files: len(files)}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	mb, _ := json.MarshalIndent(man, "", "  ")
	w, err := zw.Create("manifest.json")
	if err != nil {
		return BackupInfo{}, err
	}
	if _, err := w.Write(mb); err != nil {
		return BackupInfo{}, err
	}
	var total int64
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(Base, filepath.FromSlash(rel)))
		if err != nil {
			continue // a file rotated away mid-pack is not fatal
		}
		total += int64(len(data))
		if total > maxBackupTotal {
			return BackupInfo{}, fmt.Errorf("настройки больше %d МБ — копия не создана", maxBackupTotal>>20)
		}
		w, err := zw.Create(rel)
		if err != nil {
			return BackupInfo{}, err
		}
		if _, err := w.Write(data); err != nil {
			return BackupInfo{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return BackupInfo{}, err
	}
	if err := os.MkdirAll(backupsDir(), 0o755); err != nil {
		return BackupInfo{}, err
	}
	rb := make([]byte, 3)
	_, _ = rand.Read(rb)
	fname := time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(rb) + ".zmb"
	if err := WriteFileAtomic(filepath.Join(backupsDir(), fname), buf.Bytes()); err != nil {
		return BackupInfo{}, err
	}
	return BackupInfo{File: fname, Name: name, Created: man.Created, Size: int64(buf.Len()),
		Auto: auto, Reason: reason, App: Version, Files: len(files)}, nil
}

// AutoBackup makes a safety copy before a risky action and prunes automatic
// copies to the newest keepAutoBackups (the router keeps 5).
func AutoBackup(reason string) error {
	if _, err := CreateBackup("Автобэкап: "+reason, true, reason); err != nil {
		return err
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
	return nil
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
	if err := os.Remove(filepath.Join(backupsDir(), file)); err != nil {
		return fmt.Errorf("не удалось удалить копию: %v", err)
	}
	return nil
}

// ExportBackup returns the raw .zmb bytes of a stored copy.
func ExportBackup(file string) ([]byte, error) {
	if !validBackupFile(file) {
		return nil, fmt.Errorf("неверное имя копии")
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
	for _, f := range zr.File {
		if f.Name == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("битый манифест копии")
			}
			mb, err := io.ReadAll(io.LimitReader(rc, 64<<10))
			_ = rc.Close()
			if err != nil || json.Unmarshal(mb, &man) != nil {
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
		if !seen[rel] {
			out = append(out, BackupDiff{Path: rel, Status: "removed", CurSize: int64(len(data))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// Apply writes the archive over the current configuration: files from the
// copy replace the current ones, scoped files absent from the copy are
// removed (the preview shows them as «removed»). Callers make an auto-backup
// first and ReloadSettings afterwards.
func (b *Backup) Apply() error {
	for _, rel := range b.Files() {
		if err := WriteFileAtomic(filepath.Join(Base, filepath.FromSlash(rel)), b.files[rel]); err != nil {
			return fmt.Errorf("не удалось записать %s: %v", rel, err)
		}
	}
	for _, rel := range scopedFiles() {
		if _, ok := b.files[rel]; !ok {
			_ = os.Remove(filepath.Join(Base, filepath.FromSlash(rel)))
		}
	}
	return nil
}
