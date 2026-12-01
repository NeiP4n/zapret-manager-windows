package web

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Panel side of the settings backup (П11; the archive itself lives in
// internal/app/backup.go). An uploaded copy is parsed for the diff preview
// and stashed in tmp\ under a random id until the restore call arrives.

var (
	pendMu sync.Mutex
	pend   = map[string]string{} // id → tmp file with the uploaded .zmb
)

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
		rb := make([]byte, 6)
		_, _ = rand.Read(rb)
		id = hex.EncodeToString(rb)
		p := app.P("tmp", "import-"+id+".zmb")
		if err := app.WriteFileAtomic(p, raw); err != nil {
			return nil, err
		}
		pendMu.Lock()
		pend[id] = p
		pendMu.Unlock()
	} else {
		if bk, err = app.ReadStoredBackup(name); err != nil {
			return nil, err
		}
	}
	return M{"id": id, "info": bk.Info, "diff": bk.Diff()}, nil
}

func pendingBackup(id string) (*app.Backup, error) {
	pendMu.Lock()
	p, ok := pend[id]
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
	if p, ok := pend[id]; ok {
		_ = os.Remove(p)
		delete(pend, id)
	}
	pendMu.Unlock()
}

// RestoreBackup is the restore job: auto-backup of the current state first
// (a failed auto-backup cancels the restore — nothing is touched), then
// the copy is applied, settings are reloaded and every component is
// re-applied to the restored configuration.
func RestoreBackup(j *app.Job, bk *app.Backup) error {
	j.Say("==> Сначала сохраняем текущие настройки (автобэкап перед восстановлением)")
	if err := app.AutoBackup("перед восстановлением"); err != nil {
		return fmt.Errorf("автобэкап не удался (%v) — восстановление отменено, ничего не изменено", err)
	}
	j.Say("==> Восстанавливаем настройки из копии «%s» (от %s)", bk.Info.Name,
		time.Unix(bk.Info.Created, 0).Format("02.01.2006 15:04"))
	if err := bk.Apply(); err != nil {
		return err
	}
	app.ReloadSettings()
	j.Say("==> Переприменяем конфигурацию компонентов")
	reapplyAll(j)
	app.Event("backup", "Настройки восстановлены из копии «"+bk.Info.Name+"»")
	j.Say("==> Готово. Замечания: туннели AmneziaWG продолжают работать со старыми конфигами — перезапустите нужные вручную; если в копии другой порт панели, перезапустите службу")
	return nil
}
