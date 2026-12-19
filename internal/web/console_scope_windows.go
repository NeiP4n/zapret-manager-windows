//go:build windows

package web

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/zapretmanager/zmwin/internal/app"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const consoleUserKey = "Environment"
const consoleUserBase = "ZapretManager"
const consoleUserFolder = "CLI"
const consoleUserFile = "zmc.exe"

var consoleUser32 = windows.NewLazySystemDLL("user32.dll")

func consoleTokenIsElevated(t windows.Token) (bool, error) {
	var elevation uint32
	var size uint32
	e := windows.GetTokenInformation(t, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevation)), 4, &size)
	if e != nil || size != 4 {
		return false, errors.New("не удалось проверить права пользователя")
	}
	return elevation != 0, nil
}

// No service identity, network login or account selected by a web request.
// Only the interactive desktop's own account may install its user CLI.
func consoleDesktopToken() (windows.Token, error) {
	if app.ServiceMode {
		return 0, errors.New("пользовательская установка недоступна в режиме службы")
	}
	var session uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &session) != nil || session == 0 || session != windows.WTSGetActiveConsoleSessionId() {
		return 0, errors.New("нет локальной сессии рабочего стола")
	}
	hwnd, _, _ := consoleUser32.NewProc("GetShellWindow").Call()
	var pid uint32
	if hwnd != 0 {
		consoleUser32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	}
	if pid == 0 {
		return 0, errors.New("не найден пользователь рабочего стола")
	}
	proc, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if e != nil {
		return 0, e
	}
	defer windows.CloseHandle(proc)
	var shell, own windows.Token
	if e = windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &shell); e != nil {
		return 0, e
	}
	defer shell.Close()
	if e = windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, &own); e != nil {
		return 0, e
	}
	defer own.Close()
	su, e := shell.GetTokenUser()
	if e != nil {
		return 0, e
	}
	ou, e := own.GetTokenUser()
	if e != nil {
		return 0, e
	}
	if !su.User.Sid.Equals(ou.User.Sid) {
		return 0, errors.New("программа запущена от другого пользователя")
	}
	elevated, e := consoleTokenIsElevated(own)
	if e != nil {
		return 0, e
	}
	base := own
	if elevated {
		base, e = own.GetLinkedToken()
		if e != nil {
			return 0, e
		}
		defer base.Close()
	}
	bu, e := base.GetTokenUser()
	if e != nil {
		return 0, e
	}
	elevated, e = consoleTokenIsElevated(base)
	if e != nil || elevated || !bu.User.Sid.Equals(su.User.Sid) {
		return 0, errors.New("обычный токен текущего пользователя недоступен")
	}
	var token windows.Token
	e = windows.DuplicateTokenEx(base, windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &token)
	return token, e
}

func withConsoleDesktopUser(fn func(home, sid string) error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		var result error
		active := false
		defer func() {
			if p := recover(); p != nil {
				result = errors.New("ошибка пользовательской установки")
			}
			if !active || windows.RevertToSelf() == nil {
				runtime.UnlockOSThread()
			} else {
				// Exit the goroutine with its OS thread locked; Go retires that thread.
				result = errors.New("не удалось завершить пользовательскую операцию")
			}
			done <- result
		}()
		t, e := consoleDesktopToken()
		if e != nil {
			result = e
			return
		}
		defer t.Close()
		u, e := t.GetTokenUser()
		if e != nil {
			result = e
			return
		}
		home, e := t.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
		if e != nil || !filepath.IsAbs(home) || strings.ContainsAny(home, ";\x00\r\n\"%") || len(filepath.VolumeName(home)) != 2 {
			result = errors.New("не найден локальный каталог пользователя")
			return
		}
		if e = windows.SetThreadToken(nil, t); e != nil {
			result = e
			return
		}
		active = true
		result = fn(home, u.User.Sid.String())
	}()
	return <-done
}

func consoleLocalDir(home string) string {
	return filepath.Join(home, consoleUserBase, consoleUserFolder)
}

func consoleLocalRoot(home string, create bool) (*os.Root, error) {
	root, e := os.OpenRoot(home)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	rel := filepath.Join(consoleUserBase, consoleUserFolder)
	for _, p := range []string{consoleUserBase, rel} {
		st, e := root.Lstat(p)
		if errors.Is(e, os.ErrNotExist) && create {
			if e = root.Mkdir(p, 0700); e != nil && !errors.Is(e, os.ErrExist) {
				return nil, e
			}
			st, e = root.Lstat(p)
		}
		if e != nil {
			return nil, e
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("папка установки не является обычным каталогом")
		}
	}
	return root.OpenRoot(rel)
}

func consoleLocalVerified(root *os.Root, want [32]byte) (bool, error) {
	st, e := root.Lstat(consoleUserFile)
	if errors.Is(e, os.ErrNotExist) {
		return false, nil
	}
	if e != nil || !st.Mode().IsRegular() || st.Size() > consoleMaxSize {
		return false, errors.New("существующий файл CLI не прошёл проверку")
	}
	file, e := root.Open(consoleUserFile)
	if e != nil {
		return false, e
	}
	defer file.Close()
	after, e := file.Stat()
	if e != nil || !os.SameFile(st, after) {
		return false, errors.New("файл CLI изменился во время проверки")
	}
	b, e := io.ReadAll(io.LimitReader(file, consoleMaxSize+1))
	if e != nil || len(b) > consoleMaxSize || sha256.Sum256(b) != want {
		return false, errors.New("другая версия CLI: файл не заменён")
	}
	return true, nil
}

func userConsolePathOps() consolePathOps {
	if app.ServiceMode {
		return consolePathOps{}
	}
	probe := func() (string, bool, error) {
		var dir string
		var installed bool
		want, e := consoleReleaseDigest()
		if e != nil {
			return "", false, e
		}
		e = withConsoleDesktopUser(func(home, _ string) error {
			dir = consoleLocalDir(home)
			root, e := consoleLocalRoot(home, false)
			if errors.Is(e, os.ErrNotExist) {
				return nil
			}
			if e != nil {
				return e
			}
			defer root.Close()
			installed, e = consoleLocalVerified(root, want)
			return e
		})
		return dir, installed, e
	}
	// Do not select user scope at all if we can't prove the interactive account.
	if e := withConsoleDesktopUser(func(_, _ string) error { return nil }); e != nil {
		return consolePathOps{}
	}
	return consolePathOps{scope: "user", preflight: probe, fetch: systemConsolePathOps.fetch, expand: expandConsoleEnvironment,
		install: func(body []byte) (string, error) {
			var dir string
			want, e := consoleReleaseDigest()
			if e != nil || sha256.Sum256(body) != want {
				return "", errors.New("файл CLI не прошёл проверку")
			}
			e = withConsoleDesktopUser(func(home, _ string) error {
				dir = consoleLocalDir(home)
				root, e := consoleLocalRoot(home, true)
				if e != nil {
					return e
				}
				defer root.Close()
				f, e := root.OpenFile(consoleUserFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
				if e != nil {
					return e
				}
				_, e = f.Write(body)
				return errors.Join(e, f.Close())
			})
			return dir, e
		},
		read: func() (machineConsolePath, error) {
			var snap machineConsolePath
			e := withConsoleDesktopUser(func(_, sid string) error {
				k, e := registry.OpenKey(registry.USERS, sid+"\\"+consoleUserKey, registry.QUERY_VALUE)
				if e != nil {
					return e
				}
				defer k.Close()
				snap, e = readPathValue(k)
				return e
			})
			return snap, e
		},
		add: func(prev machineConsolePath, next string) error {
			want, e := consoleReleaseDigest()
			if e != nil {
				return e
			}
			return withConsoleDesktopUser(func(home, sid string) error {
				root, e := consoleLocalRoot(home, false)
				if e != nil {
					return e
				}
				defer root.Close()
				valid, e := consoleLocalVerified(root, want)
				if e != nil || !valid {
					return errors.New("CLI не подтверждён: PATH не изменён")
				}
				planned, _, e := consolePathPlan(prev.value, consoleLocalDir(home), expandConsoleEnvironment)
				if e != nil || next != planned {
					return errors.New("путь установки изменился")
				}
				k, e := registry.OpenKey(registry.USERS, sid+"\\"+consoleUserKey, registry.QUERY_VALUE|registry.SET_VALUE)
				if e != nil {
					return e
				}
				defer k.Close()
				now, e := readPathValue(k)
				if e != nil || now != prev {
					return errors.New("PATH уже изменился. Откройте настройки заново.")
				}
				if now.kind == registry.EXPAND_SZ {
					e = k.SetExpandStringValue("Path", next)
				} else {
					e = k.SetStringValue("Path", next)
				}
				if e != nil {
					return e
				}
				check, e := readPathValue(k)
				if e != nil || !check.existed || check.kind != prev.kind || check.value != next {
					return fmt.Errorf("не удалось подтвердить пользовательский PATH")
				}
				label, _ := windows.UTF16PtrFromString("Environment")
				var result uintptr
				consoleUser32.NewProc("SendMessageTimeoutW").Call(0xffff, 0x1a, 0, uintptr(unsafe.Pointer(label)), 2, 1200, uintptr(unsafe.Pointer(&result)))
				return nil
			})
		},
	}
}
