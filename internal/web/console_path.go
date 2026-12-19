package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// Release builds embed the matching CLI digest, never the executable.
//
//go:embed console_payload
var consolePayloadFS embed.FS
var consolePathMu sync.Mutex

func consoleReleaseDigest() ([32]byte, error) {
	var want [32]byte
	b, e := consolePayloadFS.ReadFile("console_payload/ZapretConsole.sha256")
	if e != nil {
		return want, e
	}
	raw, e := hex.DecodeString(strings.TrimSpace(string(b)))
	if e != nil || len(raw) != len(want) {
		return want, errors.New("неверная контрольная сумма CLI")
	}
	copy(want[:], raw)
	if want == ([32]byte{}) {
		return want, errors.New("пустая контрольная сумма CLI")
	}
	return want, nil
}

// CheckReleasePair verifies the companion next to this binary without installing
// it, executing it, opening a network connection or reading the machine PATH.
func CheckReleasePair() error {
	want, err := consoleReleaseDigest()
	if err != nil {
		return errors.New("в сборке нет контрольной суммы CLI")
	}
	exe, err := os.Executable()
	if err != nil {
		return errors.New("не удалось определить папку программы")
	}
	body, err := readConsoleCompanion(filepath.Dir(exe), want)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("рядом с программой нет zmc.exe")
	}
	if err != nil {
		return err
	}
	return verifyConsoleExecutable(body)
}

func verifyConsoleExecutable(body []byte) error {
	exe, e := pe.NewFile(bytes.NewReader(body))
	if e != nil {
		return errors.New("повреждённый файл CLI")
	}
	defer exe.Close()
	hdr, ok := exe.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || hdr.Subsystem != 3 || exe.FileHeader.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return errors.New("файл не является Windows x64 CLI")
	}
	return nil
}

func consolePathPlan(raw, dir string, expand func(string) string) (string, bool, error) {
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, ";\x00\r\n\"%") {
		return "", false, errors.New("недопустимый каталог PATH")
	}
	normalized := filepath.Clean(dir)
	for _, entry := range strings.Split(raw, ";") {
		candidate := strings.Trim(strings.TrimSpace(entry), "\"")
		if candidate != "" && strings.EqualFold(filepath.Clean(expand(candidate)), normalized) {
			return raw, true, nil
		}
	}
	sep := ";"
	if raw == "" || strings.HasSuffix(raw, ";") {
		sep = ""
	}
	next := raw + sep + normalized
	if len(utf16.Encode([]rune(next))) >= 32767 {
		return "", false, errors.New("системный PATH слишком длинный")
	}
	return next, false, nil
}

func removeConsolePathEntry(raw, dir string, expand func(string) string) (string, bool, error) {
	if !filepath.IsAbs(dir) {
		return raw, false, errors.New("недопустимый каталог PATH")
	}
	normalized := filepath.Clean(dir)
	entries := strings.Split(raw, ";")
	kept := make([]string, 0, len(entries))
	found := false
	for _, entry := range entries {
		candidate := strings.Trim(strings.TrimSpace(entry), "\"")
		if candidate != "" && strings.EqualFold(filepath.Clean(expand(candidate)), normalized) {
			found = true
			continue
		}
		kept = append(kept, entry)
	}
	if !found {
		return raw, false, nil
	}
	return strings.Join(kept, ";"), true, nil
}

func consoleInstallWarning() string {
	return "Установка заблокирована: не удалось подтвердить защиту папки установленного Zapret Manager. Права и PATH не изменены."
}

// portableConsoleDir returns the directory of a digest-verified zmc.exe next
// to the running Manager. It does not need the protected install folder.
func portableConsoleDir() (string, error) {
	want, err := consoleReleaseDigest()
	if err != nil {
		return "", errors.New("в этой сборке нет контрольной суммы CLI")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", errors.New("не удалось определить папку программы")
	}
	dir := filepath.Dir(exe)
	body, err := readConsoleCompanion(dir, want)
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("рядом с программой нет zmc.exe")
	}
	if err != nil {
		return "", err
	}
	if err := verifyConsoleExecutable(body); err != nil {
		return "", err
	}
	return dir, nil
}

func portableConsoleUserDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(base) || strings.ContainsAny(base, ";\x00\r\n\"%") {
		return "", errors.New("не найден локальный каталог пользователя")
	}
	return filepath.Join(base, "ZapretManager", "CLI"), nil
}

// consoleDirEnv maps a known directory to an environment variable and a
// relative path. This keeps generated shell commands portable between PCs.
func consoleDirEnv(dir, localAppData, programData string) (string, string) {
	clean := filepath.Clean(dir)
	if localAppData != "" && strings.EqualFold(clean, filepath.Clean(filepath.Join(localAppData, "ZapretManager", "CLI"))) {
		return "LOCALAPPDATA", filepath.Join("ZapretManager", "CLI")
	}
	if programData != "" && strings.EqualFold(clean, filepath.Clean(filepath.Join(programData, "ZapretManager"))) {
		return "ProgramData", "ZapretManager"
	}
	return "", ""
}

func portableConsoleDirEnv(dir string) (string, string) {
	cache, _ := os.UserCacheDir()
	return consoleDirEnv(dir, cache, os.Getenv("ProgramData"))
}

func portableConsoleVerified(dir string, want [32]byte) bool {
	path := filepath.Join(dir, "zmc.exe")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > consoleMaxSize {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(f, consoleMaxSize+1))
	return err == nil && len(body) <= consoleMaxSize && sha256.Sum256(body) == want && verifyConsoleExecutable(body) == nil
}

// portableConsoleTargetDir returns the companion directory when possible, else
// the per-user CLI folder. installed reports a digest-verified zmc.exe there.
func portableConsoleTargetDir() (dir string, installed bool, err error) {
	want, err := consoleReleaseDigest()
	if err != nil {
		return "", false, err
	}
	if dir, e := portableConsoleDir(); e == nil {
		return dir, true, nil
	}
	dir, err = portableConsoleUserDir()
	if err != nil {
		return "", false, err
	}
	return dir, portableConsoleVerified(dir, want), nil
}

func portableConsolePathState() (dir string, inPath, available bool, reason string) {
	dir, installed, err := portableConsoleTargetDir()
	if err != nil {
		return "", false, false, ""
	}
	snap, err := readUserConsolePath()
	if err != nil {
		return dir, false, true, "Не удалось прочитать PATH текущего пользователя."
	}
	_, found, err := consolePathPlan(snap.value, dir, expandConsoleEnvironment)
	if err != nil {
		return dir, false, true, err.Error()
	}
	return dir, found && installed, true, ""
}

func annotatePortableConsolePath(result M) M {
	dir, inPath, available, reason := portableConsolePathState()
	result["portable_available"] = available
	result["portable_in_path"] = inPath
	if available {
		result["portable_dir"] = dir
		if env, rel := portableConsoleDirEnv(dir); env != "" {
			result["portable_dir_env"] = env
			result["portable_dir_rel"] = rel
		}
	}
	if reason != "" {
		result["portable_blocked_reason"] = reason
	}
	return result
}

func writePortableConsole(dir string, body []byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".zmc-%x.tmp", time.Now().UnixNano()))
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(body)
	closeErr := f.Close()
	if err = errors.Join(writeErr, closeErr); err != nil {
		os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, filepath.Join(dir, "zmc.exe")); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func loadPortableConsole(ctx context.Context, want [32]byte, useASTRA bool) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, errors.New("не удалось определить папку программы")
	}
	body, err := readConsoleCompanion(filepath.Dir(exe), want)
	if err == nil {
		if err = verifyConsoleExecutable(body); err != nil {
			return nil, err
		}
		return body, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var transport http.RoundTripper
	if !useASTRA {
		transport = http.DefaultTransport
	}
	body, err = fetchPinnedConsole(ctx, app.Version, want, transport)
	if err != nil {
		return nil, err
	}
	if err = verifyConsoleExecutable(body); err != nil {
		return nil, err
	}
	return body, nil
}

// addPortableConsolePath puts a digest-verified zmc.exe beside the running
// Manager, or in the per-user CLI folder when it is missing, and adds that
// folder to the current user's PATH. It writes HKCU and needs no elevation.
func addPortableConsolePath(ctx context.Context, useASTRA bool) (M, error) {
	if app.ServiceMode {
		return nil, errors.New("добавление в PATH пользователя недоступно в режиме службы")
	}
	if err := consoleUserSessionAllowed(); err != nil {
		return nil, err
	}
	want, err := consoleReleaseDigest()
	if err != nil {
		return nil, errors.New("в этой сборке нет проверенной контрольной суммы CLI")
	}
	dir, installed, err := portableConsoleTargetDir()
	if err != nil || dir == "" {
		return nil, errors.New("не удалось определить папку пользователя для zmc.exe")
	}
	if !installed {
		body, err := loadPortableConsole(ctx, want, useASTRA)
		if err != nil {
			return nil, err
		}
		if err := writePortableConsole(dir, body); err != nil {
			return nil, fmt.Errorf("не удалось сохранить zmc.exe: %w", err)
		}
		if !portableConsoleVerified(dir, want) {
			return nil, errors.New("не удалось подтвердить установленный zmc.exe")
		}
	}
	snap, err := readUserConsolePath()
	if err != nil {
		return nil, errors.New("не удалось прочитать PATH текущего пользователя")
	}
	next, found, err := consolePathPlan(snap.value, dir, expandConsoleEnvironment)
	if err != nil {
		return nil, err
	}
	if !found {
		if err := addUserConsolePath(snap, next); err != nil {
			return nil, fmt.Errorf("не удалось обновить PATH пользователя: %w", err)
		}
	}
	return annotatePortableConsolePath(systemConsolePathOps.inspect()), nil
}

// removePortableConsolePath removes only the verified zmc directory from the
// current user's PATH. It writes HKCU and needs no elevation.
func removePortableConsolePath() (M, error) {
	if app.ServiceMode {
		return nil, errors.New("удаление из PATH пользователя недоступно в режиме службы")
	}
	if err := consoleUserSessionAllowed(); err != nil {
		return nil, err
	}
	dir, _, err := portableConsoleTargetDir()
	if err != nil || dir == "" {
		return nil, errors.New("не удалось определить папку zmc.exe")
	}
	snap, err := readUserConsolePath()
	if err != nil {
		return nil, errors.New("не удалось прочитать PATH текущего пользователя")
	}
	next, found, err := removeConsolePathEntry(snap.value, dir, expandConsoleEnvironment)
	if err != nil {
		return nil, err
	}
	if found {
		if err := removeUserConsolePath(snap, next); err != nil {
			return nil, fmt.Errorf("не удалось обновить PATH пользователя: %w", err)
		}
	}
	return annotatePortableConsolePath(systemConsolePathOps.inspect()), nil
}

type consolePathOps struct {
	scope     string
	load      func() ([]byte, error)
	preflight func() (string, bool, error)
	fetch     func(context.Context, http.RoundTripper) ([]byte, error)
	transport http.RoundTripper
	record    func(string, func() error, func() error) error
	status    func([]byte) (string, bool, error)
	install   func([]byte) (string, error)
	read      func() (machineConsolePath, error)
	add       func(machineConsolePath, string) error
	expand    func(string) string
}

var systemConsolePathOps = consolePathOps{
	preflight: func() (string, bool, error) {
		want, e := consoleReleaseDigest()
		if e != nil {
			return "", false, e
		}
		return osx.ConsoleReleaseInstallStatus(want)
	},
	fetch: func(ctx context.Context, transport http.RoundTripper) ([]byte, error) {
		want, e := consoleReleaseDigest()
		if e != nil {
			return nil, e
		}
		exe, e := os.Executable()
		if e != nil {
			return nil, errors.New("не удалось определить папку программы")
		}
		body, e := loadPinnedConsole(ctx, filepath.Dir(exe), app.Version, want, transport)
		if app.JobState("uninstall_all").Running {
			return nil, errors.New("программа удаляется")
		}
		if e != nil {
			return nil, e
		}
		if e = verifyConsoleExecutable(body); e != nil {
			return nil, e
		}
		return body, nil
	},
	status: osx.ConsoleInstallStatus, install: osx.InstallConsoleExecutable,
	read: readMachineConsolePath, add: addMachineConsolePath, expand: expandConsoleEnvironment,
	record: osx.ConfirmOwnedConsolePath,
}

func (h consolePathOps) probe() (dir string, installed bool, data []byte, err error) {
	if h.preflight != nil {
		dir, installed, err = h.preflight()
		return
	}
	data, err = h.load()
	if err != nil {
		return
	}
	dir, installed, err = h.status(data)
	return
}

func (h consolePathOps) inspect() M {
	if h.preflight != nil {
		if _, e := consoleReleaseDigest(); e != nil {
			return M{"available": false, "installed": false, "in_path": false}
		}
	}
	dir, installed, _, e := h.probe()
	if e != nil {
		warning := consoleInstallWarning()
		return annotatePortableConsolePath(M{"available": true, "installed": false, "in_path": false, "scope": h.scope, "blocked_reason": warning, "install_blocked_reason": warning, "path_blocked_reason": warning})
	}
	result := M{"available": true, "installed": installed, "in_path": false, "scope": h.scope}
	snap, e := h.read()
	if e != nil {
		result["path_blocked_reason"] = "Не удалось прочитать PATH. Ничего не изменено."
		return annotatePortableConsolePath(result)
	}
	_, found, e := consolePathPlan(snap.value, dir, h.expand)
	if e != nil {
		result["path_blocked_reason"] = e.Error()
		return annotatePortableConsolePath(result)
	}
	result["in_path"] = found && installed
	return annotatePortableConsolePath(result)
}

func (h consolePathOps) installFile(ctx context.Context) (M, error) {
	if h.preflight != nil {
		if _, e := consoleReleaseDigest(); e != nil {
			return nil, errors.New("для этой сборки нет проверенного релиза CLI")
		}
	}
	dir, installed, data, e := h.probe()
	if e != nil {
		return nil, errors.New(consoleInstallWarning())
	}
	if installed {
		return h.inspect(), nil
	}
	if h.fetch != nil {
		data, e = h.fetch(ctx, h.transport)
		if e != nil {
			return nil, e
		}
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	dest, e := h.install(data)
	if e != nil {
		return nil, errors.New(consoleInstallWarning())
	}
	verified, ok, _, e := h.probe()
	if e != nil || !ok || !strings.EqualFold(filepath.Clean(verified), filepath.Clean(dir)) || !strings.EqualFold(filepath.Clean(dest), filepath.Clean(dir)) {
		return nil, errors.New("не удалось подтвердить установленный CLI; PATH не изменён")
	}
	return h.inspect(), nil
}

func (h consolePathOps) appendPath() (M, error) {
	dir, installed, _, e := h.probe()
	if e != nil {
		return nil, errors.New(consoleInstallWarning())
	}
	if !installed {
		return nil, errors.New("сначала установите проверенный CLI")
	}
	snap, e := h.read()
	if e != nil {
		return nil, errors.New("не удалось проверить системный PATH")
	}
	next, found, e := consolePathPlan(snap.value, dir, h.expand)
	if e != nil {
		return nil, e
	}
	if found {
		return h.inspect(), nil
	}
	add := func() error { return h.add(snap, next) }
	if h.record != nil {
		e = h.record(dir, add, func() error {
			current, err := h.read()
			if err != nil {
				return err
			}
			if current.value != next || current.kind != snap.kind {
				return errors.New("PATH изменился; откат не выполнен")
			}
			return h.add(current, snap.value)
		})
	} else {
		e = add()
	}
	if e != nil {
		return nil, fmt.Errorf("CLI установлен, но PATH не обновлён: %w", e)
	}
	return h.inspect(), nil
}

func consoleInstallOptions(a Args) (consolePathOps, error) {
	return consoleInstallOptionsFor(systemConsolePathOps, a)
}

func consoleInstallOptionsFor(opts consolePathOps, a Args) (consolePathOps, error) {
	if a["confirm"] != true {
		return opts, errors.New("подтвердите установку CLI")
	}
	for key, value := range a {
		if key == "confirm" || key == "scope" {
			continue
		}
		useASTRA, ok := value.(bool)
		if key != "astra" || !ok {
			return opts, errors.New("неверный параметр установки CLI")
		}
		// Only an explicit choice on this installation may select standard HTTPS.
		if !useASTRA {
			opts.transport = http.DefaultTransport
		}
	}
	return opts, nil
}

func registerConsolePath() {
	reg("console_path_get", func(_ context.Context, _ Args) (any, error) {
		consolePathMu.Lock()
		defer consolePathMu.Unlock()
		return chooseConsoleInstallScope(systemConsolePathOps, userConsolePathOps).inspect(), nil
	})
	reg("console_cli_install", func(ctx context.Context, a Args) (any, error) {
		consolePathMu.Lock()
		defer consolePathMu.Unlock()
		opts := chooseConsoleInstallScope(systemConsolePathOps, userConsolePathOps)
		if err := consoleRequestedScope(opts, a); err != nil {
			return nil, err
		}
		opts, err := consoleInstallOptionsFor(opts, a)
		if err != nil {
			return nil, err
		}
		if app.JobState("uninstall_all").Running {
			return nil, errors.New("программа удаляется")
		}
		return opts.installFile(ctx)
	})
	reg("console_path_install", func(ctx context.Context, a Args) (any, error) {
		if a["confirm"] != true || len(a) > 2 || (len(a) == 2 && a["scope"] == nil) {
			return nil, errors.New("подтвердите изменение PATH")
		}
		consolePathMu.Lock()
		defer consolePathMu.Unlock()
		if app.JobState("uninstall_all").Running {
			return nil, errors.New("программа удаляется")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		opts := chooseConsoleInstallScope(systemConsolePathOps, userConsolePathOps)
		if err := consoleRequestedScope(opts, a); err != nil {
			return nil, err
		}
		return opts.appendPath()
	})
	reg("console_path_portable_add", func(ctx context.Context, a Args) (any, error) {
		if a["confirm"] != true {
			return nil, errors.New("подтвердите изменение PATH")
		}
		useASTRA := true
		for key, value := range a {
			if key == "confirm" {
				continue
			}
			use, ok := value.(bool)
			if key != "astra" || !ok {
				return nil, errors.New("неверный параметр добавления zmc в PATH")
			}
			useASTRA = use
		}
		consolePathMu.Lock()
		defer consolePathMu.Unlock()
		if app.JobState("uninstall_all").Running {
			return nil, errors.New("программа удаляется")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return addPortableConsolePath(ctx, useASTRA)
	})
	reg("console_path_portable_remove", func(ctx context.Context, a Args) (any, error) {
		if a["confirm"] != true || len(a) != 1 {
			return nil, errors.New("подтвердите изменение PATH")
		}
		consolePathMu.Lock()
		defer consolePathMu.Unlock()
		if app.JobState("uninstall_all").Running {
			return nil, errors.New("программа удаляется")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return removePortableConsolePath()
	})
}
