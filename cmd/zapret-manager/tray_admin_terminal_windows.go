package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func trayAdminTerminalAllowed(companion bool, session uint32, elevated bool, err error) bool {
	return companion && session != 0 && session != 0xffffffff && err == nil && !elevated
}

// Never expose the launcher through web/API/IPC. It belongs to the normal
// interactive tray companion, not the elevated host or a session-0 service.
func trayCanOpenAdminTerminal(backend trayBackend) bool {
	_, companion := backend.(pipeBackend)
	if !companion {
		return false
	}
	var session uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); err != nil {
		return false
	}
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	var elevated, size uint32
	const want = uint32(unsafe.Sizeof(elevated))
	err := windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), want, &size)
	return size == want && trayAdminTerminalAllowed(companion, session, elevated != 0, err)
}

func trayAdminTerminalLaunch(systemDirectory func() (string, error), runas func(file, args, dir string) error) error {
	dir, err := systemDirectory()
	if err != nil {
		return err
	}
	if !filepath.IsAbs(dir) || filepath.VolumeName(dir) == "" || filepath.VolumeName(dir)[0] == '\\' {
		return fmt.Errorf("не удалось подтвердить системную папку Windows")
	}
	dir = filepath.Clean(dir)
	// /d disables Command Processor AutoRun in both the user and
	// machine registry. No custom command, working directory or PATH.
	return runas(filepath.Join(dir, "cmd.exe"), "/d", dir)
}

func trayOpenAdminTerminal(hwnd uintptr) error {
	return trayAdminTerminalLaunch(windows.GetSystemDirectory, func(file, args, dir string) error {
		pFile, err := windows.UTF16PtrFromString(file)
		if err != nil {
			return err
		}
		pArgs, err := windows.UTF16PtrFromString(args)
		if err != nil {
			return err
		}
		pDir, err := windows.UTF16PtrFromString(dir)
		if err != nil {
			return err
		}
		verb := windows.StringToUTF16Ptr("runas")
		err = windows.ShellExecute(windows.Handle(hwnd), verb, pFile, pArgs, pDir, windows.SW_SHOWNORMAL)
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return nil
		}
		return err
	})
}

func trayReportAdminTerminalError(hwnd uintptr) {
	text := windows.StringToUTF16Ptr("Не удалось открыть командную строку. Попробуйте «Пуск → Командная строка → Запуск от имени администратора».")
	caption := windows.StringToUTF16Ptr("Zapret Manager")
	_, _ = windows.MessageBox(windows.HWND(hwnd), text, caption, windows.MB_ICONWARNING)
}
