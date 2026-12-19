//go:build windows

package osx

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

const consoleReceiptName = ".zmc-installed.json"
const consoleReceiptOwner = "ZapretManager Desktop CLI v1"
const consoleMaxSize = 24 << 20

var consoleLifecycleMu sync.Mutex

type consoleReceipt struct {
	Owner  string `json:"owner"`
	SHA256 string `json:"sha256"`
	Path   string `json:"owned_path,omitempty"`
}

func desktopConsoleDir() (string, error) {
	d, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", err
	}
	vol := filepath.VolumeName(d)
	if len(vol) != 2 || vol[1] != ':' || !filepath.IsAbs(d) || strings.ContainsAny(d, ";\"%\r\n\x00") {
		return "", errors.New("invalid local ProgramData location")
	}
	return filepath.Join(d, "ZapretManager", consoleInstallDir), nil
}

func pinDesktopConsole() (string, func(), error) {
	dir, err := desktopConsoleDir()
	if err != nil {
		return "", nil, err
	}
	base := filepath.Dir(dir)
	data := filepath.Dir(base)
	root := filepath.VolumeName(base) + `\`
	wide, err := windows.UTF16PtrFromString(root)
	if err != nil || windows.GetDriveType(wide) != windows.DRIVE_FIXED {
		return "", nil, errors.New("ProgramData is not on a fixed drive")
	}
	rel, err := filepath.Rel(root, base)
	if err != nil || rel == "." || strings.HasPrefix(rel, `..\`) {
		return "", nil, errors.New("invalid install root")
	}
	var paths []string
	paths = append(paths, root)
	current := root
	for _, part := range strings.Split(rel, `\`) {
		if part == "" || strings.ContainsAny(part, ":/") {
			return "", nil, errors.New("invalid install path component")
		}
		current = filepath.Join(current, part)
		paths = append(paths, current)
	}
	var handles []windows.Handle
	release := func() {
		for i := len(handles) - 1; i >= 0; i-- {
			windows.CloseHandle(handles[i])
		}
	}
	for _, p := range paths {
		// The volume root has vendor and user ACEs that vary between Windows
		// installations. ProgramData and every ancestor below it protect the
		// manager and the CLI directory.
		if p == root {
			continue
		}
		// ProgramData may allow adding children, but not changing an existing
		// child. The manager and every other ancestor must be read-only for users.
		h, err := openConsoleInstallObject(p, true, false, strings.EqualFold(p, data))
		if err != nil {
			release()
			return "", nil, fmt.Errorf("unsafe Desktop installation ancestor %q: %w", p, err)
		}
		handles = append(handles, h)
	}
	exe := filepath.Join(base, "ZapretManager.exe")
	h, err := openConsoleInstallObject(exe, false, false, false)
	if err != nil {
		release()
		return "", nil, fmt.Errorf("unsafe installed Desktop executable: %w", err)
	}
	handles = append(handles, h)
	self, err := os.Executable()
	if err != nil {
		release()
		return "", nil, err
	}
	selfStat, e1 := os.Stat(self)
	installedStat, e2 := os.Stat(exe)
	if e1 != nil || e2 != nil || !os.SameFile(selfStat, installedStat) {
		release()
		return "", nil, errors.New("Desktop is not running from its installed executable")
	}
	return dir, release, nil
}

func readConsoleManagedFile(p string, limit int) ([]byte, error) {
	h, err := openConsoleInstallObject(p, false, true, false)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), p)
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err == nil && len(b) > limit {
		err = errors.New("console managed file too large")
	}
	return b, err
}

func readConsoleOwnership(dir string) (consoleReceipt, []byte, error) {
	var rec consoleReceipt
	ents, err := os.ReadDir(dir)
	if err != nil {
		return rec, nil, err
	}
	for _, e := range ents {
		if e.Name() != consoleReceiptName && e.Name() != consoleInstallName {
			return rec, nil, fmt.Errorf("unowned file in Desktop CLI directory: %s", e.Name())
		}
	}
	meta, e1 := readConsoleManagedFile(filepath.Join(dir, consoleReceiptName), 4096)
	body, e2 := readConsoleManagedFile(filepath.Join(dir, consoleInstallName), consoleMaxSize)
	if e1 != nil && !errors.Is(e1, windows.ERROR_FILE_NOT_FOUND) {
		return rec, nil, e1
	}
	if e2 != nil && !errors.Is(e2, windows.ERROR_FILE_NOT_FOUND) {
		return rec, nil, e2
	}
	if meta == nil {
		if body != nil {
			return rec, nil, errors.New("existing CLI has no Desktop ownership receipt")
		}
		return rec, nil, nil
	}
	if rec, err = decodeConsoleReceipt(meta, dir); err != nil {
		return consoleReceipt{}, nil, err
	}
	if body != nil && !consoleReceiptMatches(rec, body) {
		return consoleReceipt{}, nil, errors.New("existing CLI digest does not match the Desktop receipt")
	}
	return rec, body, nil
}

func decodeConsoleReceipt(meta []byte, dir string) (consoleReceipt, error) {
	var rec consoleReceipt
	dec := json.NewDecoder(bytes.NewReader(meta))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rec); err != nil {
		return rec, errors.New("invalid Desktop CLI receipt")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return rec, errors.New("trailing Desktop CLI receipt data")
	}
	digest, err := hex.DecodeString(rec.SHA256)
	if err != nil || len(digest) != sha256.Size || hex.EncodeToString(digest) != rec.SHA256 || rec.Owner != consoleReceiptOwner || (rec.Path != "" && rec.Path != dir) {
		return rec, errors.New("invalid Desktop CLI ownership")
	}
	return rec, nil
}

func consoleReceiptMatches(rec consoleReceipt, body []byte) bool {
	sum := sha256.Sum256(body)
	return rec.SHA256 == hex.EncodeToString(sum[:])
}

func writeConsoleManagedFile(dir, name string, data []byte) error {
	sa, err := consoleInstallSecurity()
	if err != nil {
		return err
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".zmc-%x.tmp", random))
	tmpWide, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(tmpWide, windows.GENERIC_WRITE, 0, sa, windows.CREATE_NEW, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	f := os.NewFile(uintptr(h), tmp)
	n, writeErr := f.Write(data)
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	if err = errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	checked, err := openConsoleInstallObject(tmp, false, true, false)
	if err != nil {
		return err
	}
	windows.CloseHandle(checked)
	target, err := windows.UTF16PtrFromString(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(tmpWide, target, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func storeConsoleReceipt(dir string, rec consoleReceipt) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return writeConsoleManagedFile(dir, consoleReceiptName, data)
}

// ConsoleReleaseInstallStatus requires only a verified release digest and never
// reads a release payload or mutates the installation.
func ConsoleReleaseInstallStatus(want [32]byte) (string, bool, error) {
	consoleLifecycleMu.Lock()
	defer consoleLifecycleMu.Unlock()
	dir, release, err := pinDesktopConsole()
	if err != nil {
		return "", false, err
	}
	defer release()
	h, err := openConsoleInstallObject(dir, true, true, false)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return dir, false, nil
	}
	if err != nil {
		return dir, false, err
	}
	defer windows.CloseHandle(h)
	_, body, err := readConsoleOwnership(dir)
	if err != nil {
		return dir, false, err
	}
	return dir, len(body) > 0 && sha256.Sum256(body) == want, nil
}

func ConsoleInstallStatus(payload []byte) (string, bool, error) {
	if len(payload) == 0 {
		return "", false, errors.New("missing console executable")
	}
	return ConsoleReleaseInstallStatus(sha256.Sum256(payload))
}

// InstallConsoleExecutable accepts only release-verified bytes from the Desktop host.
func InstallConsoleExecutable(payload []byte) (string, error) {
	if len(payload) < 2 || len(payload) > consoleMaxSize || payload[0] != 'M' || payload[1] != 'Z' {
		return "", errors.New("invalid console executable")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return "", errors.New("elevated administrator required")
	}
	consoleLifecycleMu.Lock()
	defer consoleLifecycleMu.Unlock()
	dir, release, err := pinDesktopConsole()
	if err != nil {
		return "", err
	}
	defer release()
	sa, err := consoleInstallSecurity()
	if err != nil {
		return "", err
	}
	wide, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	if err = windows.CreateDirectory(wide, sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return "", err
	}
	h, err := openConsoleInstallObject(dir, true, true, false)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	prior, old, err := readConsoleOwnership(dir)
	if err != nil {
		return "", err
	}
	if bytes.Equal(old, payload) {
		return dir, nil
	}
	if err = writeConsoleManagedFile(dir, consoleInstallName, payload); err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	next := consoleReceipt{Owner: consoleReceiptOwner, SHA256: hex.EncodeToString(sum[:]), Path: prior.Path}
	if err = storeConsoleReceipt(dir, next); err != nil {
		var rollback error
		if old == nil {
			rollback = os.Remove(filepath.Join(dir, consoleInstallName))
		} else {
			rollback = writeConsoleManagedFile(dir, consoleInstallName, old)
		}
		return "", errors.Join(err, rollback)
	}
	return dir, nil
}

// ConfirmOwnedConsolePath wraps an append of the previously absent literal
// directory. Existing entries are not transferred into the install receipt.
func ConfirmOwnedConsolePath(dir string, add, rollback func() error) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("elevated administrator required")
	}
	consoleLifecycleMu.Lock()
	defer consoleLifecycleMu.Unlock()
	fixed, release, err := pinDesktopConsole()
	if err != nil {
		return err
	}
	defer release()
	if dir != fixed || add == nil || rollback == nil {
		return errors.New("expected Desktop CLI directory and PATH callbacks")
	}
	h, err := openConsoleInstallObject(fixed, true, true, false)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	rec, body, err := readConsoleOwnership(fixed)
	if err != nil {
		return err
	}
	if body == nil {
		return errors.New("Desktop CLI is not installed")
	}
	if err = add(); err != nil {
		return err
	}
	rec.Path = fixed
	if err = storeConsoleReceipt(fixed, rec); err != nil {
		return errors.Join(err, rollback())
	}
	return nil
}

// UninstallOwnedConsole preserves independent copies and unrecognized files.
// It is called by the existing authenticated Desktop uninstall job.
func UninstallOwnedConsole() error {
	consoleLifecycleMu.Lock()
	defer consoleLifecycleMu.Unlock()
	fixed, err := desktopConsoleDir()
	if err != nil {
		return err
	}
	if _, err = os.Lstat(fixed); os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("elevated administrator required")
	}
	dir, release, err := pinDesktopConsole()
	if err != nil {
		return err
	}
	defer release()
	h, err := openConsoleInstallObject(dir, true, true, false)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	rec, body, err := readConsoleOwnership(dir)
	if err != nil {
		return err
	}
	if rec.Path != "" {
		if err = RemoveExactOwnedConsolePath(rec.Path); err != nil {
			return err
		}
	}
	if body != nil {
		if err = os.Remove(filepath.Join(dir, consoleInstallName)); err != nil {
			return err
		}
	}
	if rec.Owner != "" {
		if err = os.Remove(filepath.Join(dir, consoleReceiptName)); err != nil {
			return err
		}
	}
	// Existing Desktop cleanup removes the now-empty child with its own tree.
	return nil
}
