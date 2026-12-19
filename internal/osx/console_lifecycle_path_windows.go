//go:build windows

package osx

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const consoleEnvironmentRegistry = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`

func removeOwnedConsolePathEntry(raw, dir string) (string, bool, error) {
	fields := strings.Split(raw, ";")
	index := -1
	for i, entry := range fields {
		// We store exactly the literal inserted by Desktop. Equivalent user
		// entries, variables, alternative casing and quotes are never removed.
		if entry != dir {
			continue
		}
		if index >= 0 {
			return raw, false, errors.New("duplicate literal Desktop CLI PATH entry")
		}
		index = i
	}
	if index < 0 {
		return raw, false, nil
	}
	return strings.Join(append(fields[:index], fields[index+1:]...), ";"), true, nil
}

// RemoveExactOwnedConsolePath is used only by Desktop's receipt-backed uninstall
// and as rollback after Desktop just added this canonical literal.
func RemoveExactOwnedConsolePath(dir string) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("elevated administrator required")
	}
	fixed, err := desktopConsoleDir()
	if err != nil {
		return err
	}
	if dir != fixed {
		return errors.New("refusing to alter PATH outside the Desktop CLI destination")
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, consoleEnvironmentRegistry, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer key.Close()
	raw, kind, err := key.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if kind != registry.SZ && kind != registry.EXPAND_SZ {
		return errors.New("unexpected machine PATH value type")
	}
	next, found, err := removeOwnedConsolePathEntry(raw, dir)
	if err != nil || !found {
		return err
	}
	current, currentKind, err := key.GetStringValue("Path")
	if err != nil {
		return err
	}
	if current != raw || currentKind != kind {
		return errors.New("machine PATH changed during uninstall; retry")
	}
	if kind == registry.EXPAND_SZ {
		err = key.SetExpandStringValue("Path", next)
	} else {
		err = key.SetStringValue("Path", next)
	}
	if err != nil {
		return err
	}
	verify, verifyKind, err := key.GetStringValue("Path")
	if err != nil {
		return err
	}
	if verify != next || verifyKind != kind {
		return errors.New("could not verify machine PATH cleanup")
	}
	setting, _ := windows.UTF16PtrFromString("Environment")
	var ignored uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(0xffff, 0x001a, 0, uintptr(unsafe.Pointer(setting)), 2, 1200, uintptr(unsafe.Pointer(&ignored)))
	return nil
}
