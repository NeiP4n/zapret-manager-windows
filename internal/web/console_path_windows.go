//go:build windows

package web

import (
	"errors"
	"os"
	"regexp"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const consoleEnvKey = "SYSTEM\\CurrentControlSet\\Control\\Session Manager\\Environment"
const consoleUserEnvKey = "Environment"

type machineConsolePath struct {
	value   string
	kind    uint32
	existed bool
}

func readPathValue(key registry.Key) (machineConsolePath, error) {
	value, kind, err := key.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return machineConsolePath{kind: registry.EXPAND_SZ}, nil
	}
	if err != nil {
		return machineConsolePath{}, err
	}
	if kind != registry.SZ && kind != registry.EXPAND_SZ {
		return machineConsolePath{}, errors.New("неизвестный тип системного PATH")
	}
	return machineConsolePath{value, kind, true}, nil
}

func readMachineConsolePath() (machineConsolePath, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, consoleEnvKey, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return machineConsolePath{}, err
	}
	defer key.Close()
	return readPathValue(key)
}

func addMachineConsolePath(previous machineConsolePath, next string) error {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, consoleEnvKey, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer key.Close()
	current, err := readPathValue(key)
	if err != nil {
		return err
	}
	if current != previous {
		return errors.New("PATH уже изменился. Откройте настройки заново.")
	}
	if current.value == next {
		return nil
	}
	if current.kind == registry.EXPAND_SZ {
		err = key.SetExpandStringValue("Path", next)
	} else {
		err = key.SetStringValue("Path", next)
	}
	if err != nil {
		return err
	}
	verify, err := readPathValue(key)
	if err != nil {
		return err
	}
	if !verify.existed || verify.kind != current.kind || verify.value != next {
		return errors.New("не удалось подтвердить новую запись PATH")
	}
	// Best effort: sessions/launchers may retain a previous environment until
	// the terminal application is fully restarted or the user signs in again.
	setting, _ := windows.UTF16PtrFromString("Environment")
	var ignored uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		0xffff, 0x001a, 0, uintptr(unsafe.Pointer(setting)), 2, 1200, uintptr(unsafe.Pointer(&ignored)),
	)
	return nil
}

func consoleUserSessionAllowed() error {
	var session uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &session) != nil || session == 0 || session != windows.WTSGetActiveConsoleSessionId() {
		return errors.New("нет локальной сессии рабочего стола")
	}
	return nil
}

func readUserConsolePath() (machineConsolePath, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, consoleUserEnvKey, registry.QUERY_VALUE)
	if err != nil {
		return machineConsolePath{}, err
	}
	defer key.Close()
	return readPathValue(key)
}

func addUserConsolePath(previous machineConsolePath, next string) error {
	if err := consoleUserSessionAllowed(); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, consoleUserEnvKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	current, err := readPathValue(key)
	if err != nil {
		return err
	}
	if current != previous {
		return errors.New("PATH уже изменился. Откройте настройки заново.")
	}
	if current.value == next {
		return nil
	}
	if current.kind == registry.EXPAND_SZ {
		err = key.SetExpandStringValue("Path", next)
	} else {
		err = key.SetStringValue("Path", next)
	}
	if err != nil {
		return err
	}
	verify, err := readPathValue(key)
	if err != nil {
		return err
	}
	if !verify.existed || verify.kind != current.kind || verify.value != next {
		return errors.New("не удалось подтвердить новую запись PATH")
	}
	setting, _ := windows.UTF16PtrFromString("Environment")
	var ignored uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		0xffff, 0x001a, 0, uintptr(unsafe.Pointer(setting)), 2, 1200, uintptr(unsafe.Pointer(&ignored)),
	)
	return nil
}

func removeUserConsolePath(previous machineConsolePath, next string) error {
	if err := consoleUserSessionAllowed(); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, consoleUserEnvKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	current, err := readPathValue(key)
	if err != nil {
		return err
	}
	if current != previous {
		return errors.New("PATH уже изменился. Откройте настройки заново.")
	}
	if current.value == next {
		return nil
	}
	if current.kind == registry.EXPAND_SZ {
		err = key.SetExpandStringValue("Path", next)
	} else {
		err = key.SetStringValue("Path", next)
	}
	if err != nil {
		return err
	}
	verify, err := readPathValue(key)
	if err != nil {
		return err
	}
	if verify.kind != current.kind || verify.value != next {
		return errors.New("не удалось подтвердить новую запись PATH")
	}
	setting, _ := windows.UTF16PtrFromString("Environment")
	var ignored uintptr
	windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		0xffff, 0x001a, 0, uintptr(unsafe.Pointer(setting)), 2, 1200, uintptr(unsafe.Pointer(&ignored)),
	)
	return nil
}

var consoleVarRE = regexp.MustCompile("%([^%]+)%")

func expandConsoleEnvironment(input string) string {
	return consoleVarRE.ReplaceAllStringFunc(input, func(key string) string {
		if value, ok := os.LookupEnv(key[1 : len(key)-1]); ok {
			return value
		}
		return key
	})
}
