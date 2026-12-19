package routing

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/zapretmanager/zmwin/internal/app"
)

// A refresh can be entered by both a scheduled tick and a manual operation.
// Serialize list file replacement and metadata publication within the manager.
var listRefreshMu sync.Mutex

type listCacheFile struct {
	path, data string
	remove     bool
}

// replaceListFiles replaces a related set of cache files, restoring completed
// changes on failure. Write replacements before deleting obsolete variants.
// This is an in-process rollback, not a crash-atomic multi-file transaction.
func replaceListFiles(files ...listCacheFile) (bool, error) {
	type change struct {
		file   listCacheFile
		old    []byte
		exists bool
	}
	var changes []change
	for _, file := range files {
		old, err := os.ReadFile(file.path)
		exists := err == nil
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("чтение кэша %s: %w", file.path, err)
		}
		if file.remove && !exists || !file.remove && exists && bytes.Equal(old, []byte(file.data)) {
			continue
		}
		changes = append(changes, change{file: file, old: old, exists: exists})
	}
	var applied []change
	rollback := func(cause error) (bool, error) {
		var rollbackErr error
		for i := len(applied) - 1; i >= 0; i-- {
			item := applied[i]
			var err error
			if item.exists {
				err = app.WriteFileAtomic(item.file.path, item.old)
			} else {
				err = os.Remove(item.file.path)
				if errors.Is(err, os.ErrNotExist) {
					err = nil
				}
			}
			if err != nil {
				rollbackErr = errors.Join(rollbackErr, fmt.Errorf("откат %s: %w", item.file.path, err))
			}
		}
		return rollbackErr != nil, errors.Join(cause, rollbackErr)
	}
	for _, remove := range []bool{false, true} {
		for _, item := range changes {
			if item.file.remove != remove {
				continue
			}
			var err error
			if remove {
				err = os.Remove(item.file.path)
			} else {
				err = app.WriteText(item.file.path, item.file.data)
			}
			if err != nil {
				return rollback(fmt.Errorf("запись кэша %s: %w", item.file.path, err))
			}
			applied = append(applied, item)
		}
	}
	return len(applied) > 0, nil
}
