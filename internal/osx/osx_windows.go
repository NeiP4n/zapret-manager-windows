//go:build windows

package osx

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/zapretmanager/zmwin/internal/app"
)

func devAllowed(string) bool         { return true }
func devRun(string, []string) string { return "" }
func devPS(string) string            { return "" }

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// One job object for every helper: if the manager dies, Windows kills winws/mihomo/etc. with it,
// so WinDivert never stays loaded by an orphan.
var (
	jobOnce   sync.Once
	jobHandle windows.Handle
)

func killJob() windows.Handle {
	jobOnce.Do(func() {
		h, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return
		}
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			windows.CloseHandle(h)
			return
		}
		jobHandle = h
	})
	return jobHandle
}

func attachKillOnClose(cmd *exec.Cmd) {
	j := killJob()
	if j == 0 || cmd.Process == nil {
		return
	}
	ph, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		return
	}
	_ = windows.AssignProcessToJobObject(j, ph)
	windows.CloseHandle(ph)
}

func killTree(pid int) {
	_, _ = Run(nil, 10*time.Second, "taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
}

// IsAdmin reports whether the process token is elevated.
func IsAdmin() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// Elevate relaunches the current exe with "runas" (UAC prompt) and the given arguments.
func Elevate(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(joinArgs(args))
	cwd, _ := windows.UTF16PtrFromString(app.Base)
	return windows.ShellExecute(0, verb, file, params, cwd, windows.SW_NORMAL)
}

func joinArgs(args []string) string {
	var q []string
	for _, a := range args {
		q = append(q, syscall.EscapeArg(a))
	}
	return strings.Join(q, " ")
}

// OpenURL opens a link in the default browser.
// PidsByPath returns the PIDs of processes whose image path equals
// path (case-insensitive). Candidates are pre-filtered by exe basename
// from the process snapshot; a process whose image path cannot be
// read is skipped — an unreadable path is not evidence it is ours.
func PidsByPath(path string) []int {
	var out []int
	for _, pid := range Processes()[strings.ToLower(filepath.Base(path))] {
		if strings.EqualFold(processImagePath(pid), path) {
			out = append(out, pid)
		}
	}
	return out
}

func OpenURL(u string) {
	verb, _ := windows.UTF16PtrFromString("open")
	file, _ := windows.UTF16PtrFromString(u)
	_ = windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

// Processes returns running process names (lowercase) → pids.
func Processes() map[string][]int {
	out := map[string][]int{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		n := strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))
		out[n] = append(out[n], int(e.ProcessID))
	}
	return out
}

// ---- the manager's own Windows service ----

func ServiceInstalled() bool {
	m, err := mgr.Connect()
	if err != nil {
		return false
	}
	defer m.Disconnect()
	s, err := m.OpenService(app.ServiceName)
	if err != nil {
		return false
	}
	s.Close()
	return true
}

func ServiceRunning() bool {
	m, err := mgr.Connect()
	if err != nil {
		return false
	}
	defer m.Disconnect()
	s, err := m.OpenService(app.ServiceName)
	if err != nil {
		return false
	}
	defer s.Close()
	st, err := s.Query()
	return err == nil && st.State == windows.SERVICE_RUNNING
}

func ServiceInstall(exe string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if s, err := m.OpenService(app.ServiceName); err == nil {
		defer s.Close()
		fixServiceBinPath(s, exe)
		return nil
	}
	s, err := m.CreateService(app.ServiceName, exe, mgr.Config{
		DisplayName:  app.DisplayName,
		Description:  "Обход DPI (zapret/winws), DoH, hosts, прокси и туннели — веб-панель на 127.0.0.1",
		StartType:    mgr.StartAutomatic,
		ErrorControl: mgr.ErrorNormal,
	}, "service")
	if err != nil {
		return err
	}
	defer s.Close()
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
	}, 86400)
	return nil
}

// fixServiceBinPath repairs the registered BinaryPathName when it no
// longer points at exe (e.g. the service was once registered from another
// folder): a stale path would start the wrong binary after every reboot.
// The stored value is EscapeArg(exe) + " service", so it is parsed with
// SplitBinPath, and the repair rewrites the whole Config with only the
// path changed (UpdateConfig writes every field).
func fixServiceBinPath(s *mgr.Service, exe string) {
	cfg, err := s.Config()
	if err != nil {
		app.Logf("service binPath: чтение конфига: %v", err)
		return
	}
	if got, args := SplitBinPath(cfg.BinaryPathName); strings.EqualFold(got, exe) && len(args) == 1 && args[0] == "service" {
		return
	}
	old := cfg.BinaryPathName
	cfg.BinaryPathName = syscall.EscapeArg(exe) + " " + syscall.EscapeArg("service")
	if err := s.UpdateConfig(cfg); err != nil {
		app.Logf("service binPath: исправление не удалось: %v", err)
		return
	}
	app.Logf("service binPath исправлен: %q → %q", old, cfg.BinaryPathName)
}

func ServiceStart() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(app.ServiceName)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Start(); err != nil {
		return startErr(err)
	}
	return nil
}

func ServiceStop() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(app.ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer s.Close()
	return stopWindowsService(s)
}

func stopWindowsService(s *mgr.Service) error {
	query := func() (uint32, error) {
		st, err := s.Query()
		return uint32(st.State), err
	}
	stop := func() (uint32, error) {
		st, err := s.Control(windows.SERVICE_CONTROL_STOP)
		return uint32(st.State), err
	}
	return stopServiceChecked(query, stop, windows.SERVICE_STOPPED, windows.SERVICE_STOP_PENDING, 60,
		func() { time.Sleep(250 * time.Millisecond) })
}

func ServiceRemove() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(app.ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer s.Close()
	if err := stopWindowsService(s); err != nil {
		return err
	}
	return s.Delete()
}

// ServiceState reports another (foreign) service's state, e.g. Flowseal's "zapret" or "WinDivert".
func ServiceState(name string) string {
	state, _ := ServiceStateChecked(name)
	if state == "absent" {
		return ""
	}
	return state
}

// ServiceStateChecked distinguishes a missing service from a failed SCM query.
func ServiceStateChecked(name string) (string, error) {
	m, err := mgr.Connect()
	if err != nil {
		return "", err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return "absent", nil
	}
	if err != nil {
		return "", err
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return "unknown", err
	}
	switch st.State {
	case windows.SERVICE_RUNNING:
		return "running", nil
	case windows.SERVICE_STOPPED:
		return "stopped", nil
	}
	return fmt.Sprint(st.State), nil
}

// UnloadWinDivert stops the kernel driver service after all users exit, so a new version can load.
func UnloadWinDivert() {
	for _, n := range []string{"WinDivert", "WinDivert14"} {
		_, _ = Run(nil, 15*time.Second, "sc.exe", "stop", n)
	}
}

// ServiceDisable stops a foreign service and switches it to manual start (reversible).
func ServiceDisable(name string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	if st, err := s.Query(); err == nil && st.State != windows.SERVICE_STOPPED {
		_, _ = s.Control(windows.SERVICE_CONTROL_STOP)
		for i := 0; i < 40; i++ {
			time.Sleep(250 * time.Millisecond)
			if st, err = s.Query(); err != nil || st.State == windows.SERVICE_STOPPED {
				break
			}
		}
	}
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	cfg.StartType = mgr.StartManual
	return s.UpdateConfig(cfg)
}

// KillPID terminates a foreign process tree.
func KillPID(pid int) { killTree(pid) }

// ---- console host primitives (1.3.5) ----

// ServiceStartType reads a service's configured start type.
func ServiceStartType(name string) (SvcStartType, error) {
	m, err := mgr.Connect()
	if err != nil {
		return StartTypeUnknown, err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return StartTypeUnknown, err
	}
	defer s.Close()
	cfg, err := s.Config()
	if err != nil {
		return StartTypeUnknown, err
	}
	switch cfg.StartType {
	case mgr.StartAutomatic:
		return StartTypeAutomatic, nil
	case mgr.StartManual:
		return StartTypeManual, nil
	case mgr.StartDisabled:
		return StartTypeDisabled, nil
	}
	return StartTypeUnknown, nil
}

// ServiceSetAutomatic returns a service to automatic start. ServiceInstall
// alone does not do this for an existing service (it only repairs the
// binary path), so the console → service transition calls it explicitly:
// a service left on Manual would silently never start after a reboot
// while the mode already says "service".
func ServiceSetAutomatic(name string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	if cfg.StartType == mgr.StartAutomatic {
		return nil
	}
	cfg.StartType = mgr.StartAutomatic
	return s.UpdateConfig(cfg)
}

// ServiceSetManual switches a service to manual start WITHOUT stopping
// it (1.3.10): the tray's «Автозапуск» toggle off. ServiceDisable is
// the wrong tool here — it also stops the service, while the toggle
// only decides whether the service rises at boot.
func ServiceSetManual(name string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	if cfg.StartType == mgr.StartManual {
		return nil
	}
	cfg.StartType = mgr.StartManual
	return s.UpdateConfig(cfg)
}

// ProcessAlive reports whether a process with this pid exists.
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

var kernel32 = windows.NewLazySystemDLL("kernel32.dll")

// (Removed in 1.3.8: SetConsoleTitle and SetConsoleCtrlHandler — the
// console host's window primitives. The host has no window anymore;
// logoff/shutdown reach it through the tray window's
// WM_QUERYENDSESSION instead.)

// SpawnDetached starts a detached, windowless copy of the program
// (Detach semantics: CREATE_NO_WINDOW + breakaway from the job
// object). It is how the tray-mode host respawns itself from the
// installed copy and how the update helper raises the new host after
// an update. Until 1.3.7 this was SpawnConsole with
// CREATE_NEW_CONSOLE — the raised host WAS its console window; since
// 1.3.8 the exe is a GUI-subsystem binary and the host lives in the
// tray, so the spawn must not (and cannot) produce a window.
func SpawnDetached(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Dir = app.Base
	Detach(cmd)
	return cmd.Start()
}

// attachParentProcess is ATTACH_PARENT_PROCESS for AttachConsole.
const attachParentProcess = 0xFFFFFFFF

// AttachParentConsole attaches this process to the console of its
// parent process and rebinds the standard streams to it (1.3.8). The
// exe is a GUI-subsystem binary (build.sh: -H windowsgui), so it owns
// no console and its os.Stdout/os.Stdin start out invalid; when the
// user runs a terminal command (version, help, menu, install…) from
// cmd/PowerShell, attaching to the parent's console makes printing
// and reading work exactly like a console binary. Launched from
// Explorer (double-click, shortcut, the logon Run entry) the parent
// has no console, the attach fails, and the process stays windowless
// — which is the whole point. Returns whether a console was attached.
func AttachParentConsole() bool {
	r, _, _ := kernel32.NewProc("AttachConsole").Call(attachParentProcess)
	if r == 0 {
		return false
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
	return true
}

// SpawnTrayAsUser starts the tray companion in the ACTIVE CONSOLE
// session, running as that session's user (1.3.7, D1). The service
// lives in session 0: a plain CreateProcess from it would put the
// companion in session 0 too — alive but invisible, which is exactly
// how 1.3.6 shipped (the icon then appeared only at the next logon,
// from the Run entry, and never after a self-update or a service
// start). The honest mechanism is the session's own token:
// WTSQueryUserToken → DuplicateTokenEx (primary) →
// CreateProcessAsUser on the interactive desktop, with the user's
// environment block. Best-effort by contract: callers log the error
// and move on — the Run entry still raises the companion at logon.
func SpawnTrayAsUser(exe string) error { return spawnInteractive(exe, "tray") }

func spawnInteractive(exe, command string) error {
	session := windows.WTSGetActiveConsoleSessionId()
	if session == 0 || session == 0xFFFFFFFF {
		return fmt.Errorf("нет активной пользовательской сессии")
	}
	var userTok windows.Token
	if err := windows.WTSQueryUserToken(session, &userTok); err != nil {
		return fmt.Errorf("токен сессии %d: %w", session, err)
	}
	defer userTok.Close()
	var primary windows.Token
	if err := windows.DuplicateTokenEx(userTok, windows.TOKEN_ALL_ACCESS, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary); err != nil {
		return fmt.Errorf("дубль токена сессии: %w", err)
	}
	defer primary.Close()
	var envBlock *uint16
	var flags uint32
	if err := windows.CreateEnvironmentBlock(&envBlock, primary, false); err == nil && envBlock != nil {
		flags |= windows.CREATE_UNICODE_ENVIRONMENT
		defer windows.DestroyEnvironmentBlock(envBlock)
	}
	desktop, err := windows.UTF16PtrFromString(`winsta0\default`)
	if err != nil {
		return err
	}
	si := &windows.StartupInfo{Desktop: desktop}
	si.Cb = uint32(unsafe.Sizeof(*si))
	cmdline, err := windows.UTF16PtrFromString(joinArgs([]string{exe, command}))
	if err != nil {
		return err
	}
	dir, err := windows.UTF16PtrFromString(app.Base)
	if err != nil {
		return err
	}
	var pi windows.ProcessInformation
	if err := windows.CreateProcessAsUser(primary, nil, cmdline, nil, nil, false, flags, envBlock, dir, si, &pi); err != nil {
		return fmt.Errorf("CreateProcessAsUser: %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)
	_ = windows.CloseHandle(pi.Process)
	return nil
}

// ---- the console session mutex ----
//
// Local\ZapretManagerConsole marks "a console host lives in this
// session". The mutex is per-session on purpose: another Windows
// session's host is caught by the panel-port guard instead (11.9).

var consoleMutex windows.Handle

// TryConsoleMutex attempts to take the console mutex without waiting.
// acquired=false means a live host in this session holds it. abandoned
// reports that the previous owner died without releasing (a hard kill) —
// the mutex is ours, and the dirty-exit healing is driven by
// running.lock, not by this flag.
func TryConsoleMutex() (acquired, abandoned bool) {
	name, _ := windows.UTF16PtrFromString(`Local\ZapretManagerConsole`)
	h, _ := windows.CreateMutex(nil, false, name)
	if h == 0 {
		return false, false
	}
	ev, _ := windows.WaitForSingleObject(h, 0)
	switch ev {
	case windows.WAIT_OBJECT_0:
		consoleMutex = h
		return true, false
	case windows.WAIT_ABANDONED:
		consoleMutex = h
		return true, true
	}
	windows.CloseHandle(h)
	return false, false
}

// ReleaseConsoleMutex releases a mutex taken by TryConsoleMutex.
func ReleaseConsoleMutex() {
	if consoleMutex != 0 {
		windows.ReleaseMutex(consoleMutex)
		windows.CloseHandle(consoleMutex)
		consoleMutex = 0
	}
}

// ConsoleMutexHeld reports whether another process in this session
// holds the console mutex (it acquires and immediately releases it
// otherwise, so it never blocks a real host starting a moment later).
func ConsoleMutexHeld() bool {
	acquired, _ := TryConsoleMutex()
	if acquired {
		ReleaseConsoleMutex()
		return false
	}
	return true
}

// Detach makes a helper process independent of the service (survives its stop).
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP | 0x01000000 /* CREATE_BREAKAWAY_FROM_JOB */}
}

// startErr переводит сырую ошибку старта службы на человеческий язык для самого
// частого случая — блокировки неподписанного exe Защитником Windows (ошибка 225,
// ERROR_VIRUS_INFECTED: «file contains a virus or potentially unwanted software»).
func startErr(err error) error {
	var en windows.Errno
	low := strings.ToLower(err.Error())
	if (errors.As(err, &en) && en == 225) || strings.Contains(low, "virus") || strings.Contains(low, "potentially unwanted") {
		return fmt.Errorf("служба не запустилась: Защитник Windows заблокировал ZapretManager.exe\n" +
			"(ошибка 225 — файл принят за вирус или нежелательное ПО).\n\n" +
			"Что делать:\n" +
			"1. Безопасность Windows → Защита от вирусов и угроз → Журнал защиты → разрешить ZapretManager.exe.\n" +
			"2. Добавить папку %%ProgramData%%\\ZapretManager в исключения Защитника.\n" +
			"3. Запустить установку ещё раз от имени администратора.\n\n" +
			"Подробнее — в README, раздел «Если Windows Defender блокирует установку»")
	}
	return err
}
