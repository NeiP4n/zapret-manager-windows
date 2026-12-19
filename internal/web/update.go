package web

import (
	"bytes"
	"debug/pe"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// Self-update from this project's GitHub releases.
const (
	SelfRepo  = "NeiP4n/zapret-manager-windows"
	SelfAsset = "ZapretManager.exe"
)

// newerVersion reports a > b for dotted versions; the implementation lives
// in app (app.NewerVersion) so the launcher's downgrade gate shares it.
func newerVersion(a, b string) bool { return app.NewerVersion(a, b) }

type SelfInfo struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Newer   bool   `json:"newer"`
	URL     string `json:"url"`
	Checked int64  `json:"checked"`
	// Failed is the target version of a self-update that did not take
	// effect ("" when every update applied). Read fresh from the update
	// marker on every SelfCheck — it must not ride the release cache.
	Failed string `json:"failed"`
}

var (
	selfMu    sync.Mutex
	selfCache SelfInfo
)

func SelfCheck(force bool) SelfInfo {
	selfMu.Lock()
	defer selfMu.Unlock()
	if force || selfCache.Checked == 0 || time.Since(time.Unix(selfCache.Checked, 0)) >= 3*time.Hour {
		tag := app.LatestTag(nil, SelfRepo)
		selfCache = SelfInfo{Current: app.Version, Latest: strings.TrimPrefix(tag, "v"), Checked: time.Now().Unix(),
			URL: app.GHMain + "/" + SelfRepo + "/releases/latest"}
		selfCache.Newer = tag != "" && newerVersion(tag, app.Version)
	}
	info := selfCache
	info.Failed = updateFailedTarget()
	return info
}

// ---- the self-update result marker (state/selfupdate.json) ----
//
// SelfUpdate writes the marker after the exe swap, before the restart; the
// NEW service process settles it at boot (CheckUpdateMarker). A failed
// update stays visible in the panel (SelfInfo.Failed) instead of looping
// the "update available" banner at a user whose update never applied.

type updateMarker struct {
	Target string `json:"target"`
	From   string `json:"from"`
	Ts     int64  `json:"ts"`
	Status string `json:"status"` // pending | failed (applied clears the file)
	Helper string `json:"helper,omitempty"`
}

var updateKV = app.NewKV("selfupdate")

func loadUpdateMarker() (updateMarker, bool) {
	if !app.Exists(app.P("state", "selfupdate.json")) {
		return updateMarker{}, false
	}
	var m updateMarker
	updateKV.Load(&m)
	return m, m.Target != ""
}

func clearUpdateMarker() { _ = os.Remove(app.P("state", "selfupdate.json")) }

func markUpdatePending(target string) {
	_ = updateKV.Save(updateMarker{Target: target, From: app.Version, Ts: time.Now().Unix(), Status: "pending"})
}

// NoteUpdateHelper records the restart helper's outcome in the marker.
func NoteUpdateHelper(result string) {
	m, ok := loadUpdateMarker()
	if !ok {
		return
	}
	m.Helper = result
	_ = updateKV.Save(m)
}

// CheckUpdateMarker settles a pending marker against the version this
// process actually runs. Called by core at service boot (service mode
// only): applied — the marker is cleared; anything else — the update did
// not take effect and the marker stays "failed" for the panel to show.
func CheckUpdateMarker() {
	m, ok := loadUpdateMarker()
	if !ok || m.Status != "pending" {
		return
	}
	if app.Version == m.Target {
		app.Logf("self-update: %s → %s — обновление применилось", m.From, m.Target)
		clearUpdateMarker()
		return
	}
	m.Status = "failed"
	_ = updateKV.Save(m)
	app.Logf("self-update: обновление до %s не применилось — служба работает на %s (помощник перезапуска: %s)", m.Target, app.Version, m.Helper)
}

// updateFailedTarget returns the target of a failed update for the panel,
// clearing the marker if the running version has caught up with the target
// meanwhile (e.g. a manual file upgrade finished the job).
func updateFailedTarget() string {
	m, ok := loadUpdateMarker()
	if !ok || m.Status != "failed" {
		return ""
	}
	if app.Version == m.Target {
		clearUpdateMarker()
		return ""
	}
	return m.Target
}

// SelfUpdate downloads the latest ZapretManager.exe, swaps it in and restarts the service.
func SelfUpdate(j *app.Job) error {
	// An auto-backup before a risky action (П11): if the new version
	// misbehaves, the settings can be rolled back from the copy.
	if err := app.AutoBackup("перед обновлением Zapret Manager"); err != nil {
		j.Say("!! Автобэкап не удался (%v) — продолжаем без него", err)
	}
	info := SelfCheck(true)
	if info.Latest == "" {
		return fmt.Errorf("не удалось узнать последнюю версию — проверьте доступ к GitHub или смените зеркало")
	}
	if !info.Newer {
		j.Say("==> У вас последняя версия (%s)", app.Version)
		return nil
	}
	j.Say("==> Обновляем Zapret Manager %s → %s", app.Version, info.Latest)
	url := fmt.Sprintf("%s/%s/releases/download/v%s/%s", app.GHMain, SelfRepo, info.Latest, SelfAsset)
	dst := app.ExePath()
	tmp := dst + ".new"
	j.Say("==> Скачиваем %s", url)
	if err := app.Download(j.Ctx(), url, tmp, 4, j); err != nil {
		return err
	}
	b, err := os.ReadFile(tmp)
	if err != nil || validateUpdateExe(b) != nil {
		os.Remove(tmp)
		return fmt.Errorf("скачанный файл не похож на программу Windows — обновление отменено")
	}
	j.Say("   ✓ Файл проверен (%d КБ)", len(b)>>10)
	if app.Dev {
		os.Remove(tmp)
		j.Say("==> [dev] замена exe и перезапуск службы пропущены")
		return nil
	}
	// a running exe can be renamed on Windows: old → .old, new → ZapretManager.exe
	_ = os.Remove(dst + ".old")
	if app.Exists(dst) {
		if err := os.Rename(dst, dst+".old"); err != nil {
			os.Remove(tmp)
			return fmt.Errorf("не удалось заменить программу: %v", err)
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Rename(dst+".old", dst)
		return fmt.Errorf("не удалось заменить программу: %v", err)
	}
	MarkUpdated(app.Version, info.Latest) // «Что нового» after the restart (П11)
	markUpdatePending(info.Latest)
	switch {
	case app.ServiceMode:
		j.Say("==> Файл заменён — перезапускаем службу, панель переподключится через несколько секунд")
	case app.ConsoleMode:
		j.Say("==> Обновлено до %s — программа сейчас перезапустится", info.Latest)
	default:
		j.Say("==> Файл заменён — перезапускаем программу, панель переподключится через несколько секунд")
	}
	if err := restartViaHelper(); err != nil {
		if rbErr := rollbackExeSwap(dst); rbErr != nil {
			return fmt.Errorf("%v; откат exe не удался: %v", err, rbErr)
		}
		j.Say("!! Перезапуск не удался — возвращён прежний exe")
		return err
	}
	return nil
}

// validateUpdateExe checks the download is a plausible 64-bit Windows
// PE executable, not just an MZ prefix: a truncated or wrong-arch
// asset must never replace the working binary. This is format
// validation, not authenticity: the release carries no signature or
// checksum asset, so trust still rests on HTTPS to GitHub (or the
// user-configured mirror).
func validateUpdateExe(b []byte) error {
	if len(b) < 1<<20 || !bytes.HasPrefix(b, []byte("MZ")) {
		return fmt.Errorf("too small or not MZ")
	}
	f, err := pe.NewFile(bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer f.Close()
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return fmt.Errorf("unexpected machine %x", f.Machine)
	}
	oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || oh.Magic != 0x20b {
		return fmt.Errorf("not a PE32+ executable")
	}
	if f.Characteristics&pe.IMAGE_FILE_DLL != 0 {
		return fmt.Errorf("DLL, not an executable")
	}
	return nil
}

// rollbackExeSwap undoes the exe swap when the restart helper could
// not even start: the old binary goes back so the next manual start
// runs the known-good version instead of the unproven one.
func rollbackExeSwap(dst string) error {
	if err := os.Rename(dst, dst+".failed"); err != nil {
		return err
	}
	if err := os.Rename(dst+".old", dst); err != nil {
		_ = os.Rename(dst+".failed", dst)
		return err
	}
	return nil
}

// restartViaHelper hands the restart after a self-update to a detached
// copy of the (already swapped-in) binary. Which helper runs is chosen
// by the HOST FACT, not by the configured mode (1.3.5): in service mode
// the "restart-helper" stops the service, waits for the stopped state
// and starts it again with retries; in any foreground host (the console
// window, a `run`) there is no service to restart, so the
// "console-restart-helper" waits for this process to exit and raises a
// fresh console from the installed copy. Both record the outcome in the
// update marker. The old cmd script with ping pauses verified nothing
// and reported nothing.
func restartViaHelper() error {
	if !app.ServiceMode {
		return restartViaConsoleHelper()
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("не удалось определить путь программы для перезапуска: %v", err)
	}
	cmd := exec.Command(self, "restart-helper")
	cmd.Dir = filepath.Dir(app.ExePath())
	osx.Detach(cmd)
	if err := cmd.Start(); err != nil {
		app.Logf("self-update restart-helper: %v", err)
		NoteUpdateHelper("не удалось запустить помощника перезапуска: " + err.Error())
		return fmt.Errorf("файл обновлён, но перезапуск службы не запустился (%v) — перезапустите службу вручную: sc start %s", err, app.ServiceName)
	}
	return nil
}

// restartViaConsoleHelper arms the host restart after a self-update
// (1.3.5): the helper gets this process's pid and waits for it to die;
// in tray mode the host is asked to exit through the normal path
// (app.RequestExit → the host's exit watcher), so the death the
// helper waits for is the orderly Shutdown. A foreground `run` gets
// the same helper — it has no exit watcher, and the helper's grace
// period covers a manual close.
func restartViaConsoleHelper() error {
	cmd := exec.Command(app.ExePath(), "console-restart-helper", strconv.Itoa(os.Getpid()))
	cmd.Dir = filepath.Dir(app.ExePath())
	osx.Detach(cmd)
	if err := cmd.Start(); err != nil {
		app.Logf("self-update console-restart-helper: %v", err)
		NoteUpdateHelper("не удалось запустить помощника перезапуска: " + err.Error())
		return fmt.Errorf("файл обновлён, но перезапуск не запустился (%v) — запустите программу снова", err)
	}
	if app.ConsoleMode {
		app.RequestExit()
	}
	return nil
}
