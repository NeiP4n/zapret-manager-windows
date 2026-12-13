package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// AppearanceMu serializes all appearance writers and backup snapshots/restores.
// Acquire it before any settings lock, never while holding setMu.
var AppearanceMu sync.Mutex

// RecoveryRequiredError means at least one rollback action failed. The caller
// must not report success or automatically retry the failed mutation.
type RecoveryRequiredError struct {
	Cause        error
	Rollback     error
	RecoveryPath string
}

func (e *RecoveryRequiredError) Error() string {
	return fmt.Sprintf("RecoveryRequired: операция не завершена (%v); откат не завершён (%v); снимок: %s", e.Cause, e.Rollback, e.RecoveryPath)
}
func (e *RecoveryRequiredError) Unwrap() error { return e.Cause }

// FileChange is a fully prepared write or removal, not an archive-supplied path.
type FileChange struct {
	Path   string
	Data   []byte
	Remove bool
}

// FileOps permits deterministic failure injection; nil functions use the
// production filesystem. Rollback uses the same operations.
type FileOps struct {
	Write  func(string, []byte, fs.FileMode) error
	Remove func(string) error
}

type fileSnapshot struct {
	path   string
	exists bool
	data   []byte
	mode   fs.FileMode
}

// GuardAppearancePath validates each actual destination node, including
// Windows junctions/reparse points, before any read, delete or rename.
// It also refuses symlinks on Linux, instead of resolving outside Base.
func GuardAppearancePath(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(Base, abs)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return fmt.Errorf("путь вне каталога настроек: %s", path)
	}
	for cur := filepath.Clean(Base); ; {
		fi, err := os.Lstat(cur)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil {
			reparse, e := appearanceReparsePoint(cur)
			if e != nil {
				return e
			}
			if fi.Mode()&os.ModeSymlink != 0 || reparse {
				return fmt.Errorf("reparse point недопустим: %s", cur)
			}
		}
		if cur == abs {
			break
		}
		break
	}
	cur := filepath.Clean(Base)
	parts := strings.Split(rel, string(os.PathSeparator))
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		reparse, e := appearanceReparsePoint(cur)
		if e != nil {
			return e
		}
		if fi.Mode()&os.ModeSymlink != 0 || reparse {
			return fmt.Errorf("reparse point недопустим: %s", cur)
		}
		if i < len(parts)-1 && !fi.IsDir() {
			return fmt.Errorf("не каталог: %s", cur)
		}
	}
	return nil
}

// snapshotFile rejects symlinks, directory/file collisions and paths outside
// Base before the first write. Missing ancestor directories are recorded too.
func snapshotFile(path string, missing map[string]bool) (fileSnapshot, error) {
	s := fileSnapshot{path: path, mode: 0644}
	if err := GuardAppearancePath(path); err != nil {
		return s, err
	}
	rel, err := filepath.Rel(Base, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return s, fmt.Errorf("путь вне каталога настроек: %s", path)
	}
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		fi, err := os.Lstat(d)
		if os.IsNotExist(err) {
			missing[d] = true
		} else if err != nil {
			return s, err
		} else if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return s, fmt.Errorf("недопустимый каталог: %s", d)
		}
		if filepath.Clean(d) == filepath.Clean(Base) {
			break
		}
		if filepath.Dir(d) == d {
			return s, fmt.Errorf("путь вне базы: %s", path)
		}
	}
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if !fi.Mode().IsRegular() {
		return s, fmt.Errorf("не обычный файл: %s", path)
	}
	s.exists, s.mode = true, fi.Mode()
	s.data, err = os.ReadFile(path)
	return s, err
}

func sameSnapshot(s fileSnapshot) bool {
	fi, err := os.Lstat(s.path)
	if !s.exists {
		return os.IsNotExist(err)
	}
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != s.mode.Perm() {
		return false
	}
	b, err := os.ReadFile(s.path)
	return err == nil && bytes.Equal(b, s.data)
}

// saveRecoverySnapshot writes a private, durable pre-mutation snapshot. It is
// outside the backup scope. On failed rollback it remains for manual recovery.
func saveRecoverySnapshot(snaps []fileSnapshot, missing map[string]bool, metadata *AppearanceSnapshot) (string, error) {
	if fi, err := os.Lstat(Base); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("недопустимая база оформления: %v", err)
	}
	if fi, err := os.Lstat(P("tmp")); err == nil && (!fi.IsDir() || fi.Mode()&os.ModeSymlink != 0) {
		return "", fmt.Errorf("недопустимый каталог снимков")
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := GuardAppearancePath(P("tmp", "appearance-recovery-snapshot")); err != nil {
		return "", err
	}
	if err := appearanceEnsureDir(P("tmp")); err != nil {
		return "", err
	}
	dir, err := appearanceMkdirTemp(P("tmp"), "appearance-recovery-")
	if err != nil {
		return "", err
	}
	// Only snapshot.json may be removed; unknown entries block cleanup.
	// A cleanup failure leaves a recovery location and is never ignored.
	fail := func(cause error) (string, error) {
		if cleanupErr := appearanceCleanupRecovery(dir); cleanupErr != nil {
			return "", &RecoveryRequiredError{Cause: cause, Rollback: cleanupErr, RecoveryPath: dir}
		}
		return "", cause
	}
	type entry struct {
		Path   string
		Exists bool
		Mode   fs.FileMode
		Data   []byte
	}
	record := struct {
		Files       []entry
		MissingDirs []string
		Appearance  *AppearanceSnapshot
	}{Appearance: metadata}
	for _, s := range snaps {
		rel, err := filepath.Rel(Base, s.path)
		if err != nil {
			return fail(err)
		}
		record.Files = append(record.Files, entry{filepath.ToSlash(rel), s.exists, s.mode, s.data})
	}
	for d := range missing {
		rel, err := filepath.Rel(Base, d)
		if err != nil {
			return fail(err)
		}
		record.MissingDirs = append(record.MissingDirs, filepath.ToSlash(rel))
	}
	sort.Strings(record.MissingDirs)
	b, err := json.Marshal(record)
	if err == nil {
		err = atomicAppearanceWrite(filepath.Join(dir, "snapshot.json"), b, 0600)
	}
	if err != nil {
		return fail(err)
	}
	return dir, nil
}

// appearanceCleanupRecovery removes only known-owned objects. It never uses
// recursive path-based removal: an unexpected child must cause an error,
// leaving recovery material in place for manual inspection.
func appearanceCleanupRecovery(dir string) error {
	if err := appearanceSecureRemove(filepath.Join(dir, "snapshot.json")); err != nil && !appearanceIsNotExist(err) {
		return fmt.Errorf("не удалось удалить файл снимка %s: %w", dir, err)
	}
	if err := appearanceSecureRemoveDir(dir); err != nil && !appearanceIsNotExist(err) {
		return fmt.Errorf("не удалось удалить каталог снимка %s: %w", dir, err)
	}
	return nil
}

// ApplyFileChanges snapshots every target before the first mutation. The
// optional finish must be a final checked operation (e.g. atomic theme write).
// It must either succeed or report its own rollback failure. Only paths this
// transaction attempted to change are restored, never unrelated settings.
// AppearanceSnapshot records the old logical fields independently of
// settings.json, so recovery of an appearance-only operation never restores
// unrelated settings fields. Skin is derived from Theme.
type AppearanceSnapshot struct {
	Theme    string
	Skin     string
	Active   string
	Revision uint64
}

func ApplyFileChanges(changes []FileChange, ops FileOps, finish func() error, metadata *AppearanceSnapshot) error {
	return ApplyFileChangesWithRollback(changes, ops, finish, nil, metadata)
}

// ApplyFileChangesWithRollback retains the pre-change recovery material until
// the required post-write operation (such as service reapply) has succeeded.
// On failure it restores files first, then compensates the external effect.
func ApplyFileChangesWithRollback(changes []FileChange, ops FileOps, finish, undo func() error, metadata *AppearanceSnapshot) (resultErr error) {
	if ops.Write == nil {
		ops.Write = atomicAppearanceWrite
	}
	if ops.Remove == nil {
		ops.Remove = appearanceSecureRemove
	}
	missing := map[string]bool{}
	seen := map[string]bool{}
	snaps := make([]fileSnapshot, len(changes))
	for i, c := range changes {
		key := strings.ToUpper(filepath.Clean(c.Path))
		if seen[key] {
			return fmt.Errorf("повторный путь транзакции: %s", c.Path)
		}
		for old := range seen {
			if strings.HasPrefix(old, key+string(os.PathSeparator)) || strings.HasPrefix(key, old+string(os.PathSeparator)) {
				return fmt.Errorf("конфликт файла и каталога: %s", c.Path)
			}
		}
		seen[key] = true
		s, err := snapshotFile(c.Path, missing)
		if err != nil {
			return fmt.Errorf("снимок %s: %w", c.Path, err)
		}
		snaps[i] = s
	}
	// A real snapshot must exist before a single target is modified.
	recovery, err := saveRecoverySnapshot(snaps, missing, metadata)
	if err != nil {
		return fmt.Errorf("не удалось сохранить снимок оформления: %w", err)
	}
	retain := false
	defer func() {
		if retain {
			return
		}
		if cleanupErr := appearanceCleanupRecovery(recovery); cleanupErr != nil {
			cause := resultErr
			if cause == nil {
				cause = fmt.Errorf("операция завершена, но очистка recovery не подтверждена")
			}
			resultErr = &RecoveryRequiredError{Cause: cause, Rollback: cleanupErr, RecoveryPath: recovery}
		}
	}()
	attempted := 0
	rollback := func(cause error) error {
		var failures []error
		for i := attempted - 1; i >= 0; i-- {
			s := snaps[i]
			if sameSnapshot(s) {
				continue
			}
			var err error
			if s.exists {
				err = ops.Write(s.path, s.data, s.mode)
			} else {
				err = ops.Remove(s.path)
				if os.IsNotExist(err) {
					err = nil
				}
			}
			if err != nil || !sameSnapshot(s) {
				failures = append(failures, fmt.Errorf("%s: откат не подтверждён (%v)", s.path, err))
			}
		}
		dirs := make([]string, 0, len(missing))
		for d := range missing {
			dirs = append(dirs, d)
		}
		sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
		for _, d := range dirs {
			if err := appearanceSecureRemoveDir(d); err != nil && !appearanceIsNotExist(err) {
				failures = append(failures, fmt.Errorf("%s: %w", d, err))
			}
		}
		if len(failures) == 0 && undo != nil {
			if err := undo(); err != nil {
				failures = append(failures, fmt.Errorf("не удалось восстановить применение компонентов: %w", err))
			}
		}
		if len(failures) != 0 {
			retain = true
			return &RecoveryRequiredError{Cause: cause, Rollback: errors.Join(failures...), RecoveryPath: recovery}
		}
		return cause
	}
	for i, c := range changes {
		if err := GuardAppearancePath(c.Path); err != nil {
			return rollback(fmt.Errorf("недопустимый путь перед записью: %w", err))
		}
		s := snaps[i]
		attempted = i + 1
		var err error
		if c.Remove {
			if s.exists {
				err = ops.Remove(c.Path)
			}
		} else {
			err = ops.Write(c.Path, c.Data, s.mode)
		}
		if err == nil {
			if c.Remove {
				if _, e := os.Lstat(c.Path); !os.IsNotExist(e) {
					err = fmt.Errorf("удаление не подтверждено: %v", e)
				}
			} else {
				fi, e := os.Lstat(c.Path)
				if e != nil || !fi.Mode().IsRegular() {
					err = fmt.Errorf("запись не подтверждена: %v", e)
				} else {
					b, e := os.ReadFile(c.Path)
					if e != nil || !bytes.Equal(b, c.Data) {
						err = fmt.Errorf("запись не подтверждена: %v", e)
					}
				}
			}
		}
		if err != nil {
			return rollback(fmt.Errorf("изменение %s: %w", c.Path, err))
		}
	}
	if finish != nil {
		if err := finish(); err != nil {
			return rollback(err)
		}
	}
	return nil
}

// SetThemeChecked changes only the theme field using the latest settings
// under setMu. It is the last operation of an appearance transaction;
// a failed write leaves both the cached settings and disk unchanged.
func SetThemeChecked(theme string) error {
	setMu.Lock()
	defer setMu.Unlock()
	loadLocked()
	next := *cur
	next.Theme = theme
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := ApplyFileChanges([]FileChange{{Path: settingsPath(), Data: b}}, FileOps{}, nil, nil); err != nil {
		return err
	}
	cur = &next
	return nil
}

// WriteAppearanceFile performs a destination-anchored atomic write under Base.
// Callers serialize with AppearanceMu when modifying shared appearance state.
func WriteAppearanceFile(path string, data []byte) error {
	return atomicAppearanceWrite(path, data, 0600)
}

// RemoveAppearanceFile removes by a directory-anchored file handle on Windows.
func RemoveAppearanceFile(path string) error { return appearanceSecureRemove(path) }

// RemoveAppearanceDir removes one empty owned directory using native Windows
// handles. No recursive deletion is permitted during appearance rollback.
func RemoveAppearanceDir(path string) error { return appearanceSecureRemoveDir(path) }
