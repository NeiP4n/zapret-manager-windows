//go:build windows

package osx

import (
	"net"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---- running processes with image paths ----

// AppProcesses returns running programs by lowercase exe basename. The
// image path is best-effort: QueryFullProcessImageName is denied for
// services and other users' elevated processes — those entries keep an
// empty path and stay visible (Р-8: show by basename, never hide).
func AppProcesses() map[string]AppProc {
	out := map[string]AppProc{}
	for name, pids := range Processes() {
		ap := AppProc{PIDs: pids}
		for _, pid := range pids {
			if p := processImagePath(pid); p != "" {
				ap.Path = p
				break
			}
		}
		out[name] = ap
	}
	return out
}

func processImagePath(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH*2)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// ---- installed applications (Uninstall registry) ----

var uninstallKeys = []string{
	`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
	`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
}

// InstalledApps enumerates the Uninstall keys: HKLM (both views) plus
// the DESKTOP USER's per-user keys. In console/foreground mode that is
// the process's own HKCU; under the service the process's HKCU is the
// service account's hive — useless — so the interactive user's hive
// is read through HKEY_USERS\<SID> instead (1.3.7, H5: in 1.3.6
// per-user installs — Discord, Telegram, VS Code user setup — simply
// never appeared in the picker while the panel was service-hosted).
func InstalledApps() []InstalledApp {
	var out []InstalledApp
	seen := map[string]bool{}
	add := func(root registry.Key, path string) {
		k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			return
		}
		defer k.Close()
		names, err := k.ReadSubKeyNames(-1)
		if err != nil {
			return
		}
		for _, n := range names {
			sk, err := registry.OpenKey(root, path+`\`+n, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			dn, _, _ := sk.GetStringValue("DisplayName")
			if sc, _, _ := sk.GetIntegerValue("SystemComponent"); sc == 1 {
				sk.Close()
				continue
			}
			icon, _, _ := sk.GetStringValue("DisplayIcon")
			sk.Close()
			dn = strings.TrimSpace(dn)
			if dn == "" || seen[strings.ToLower(dn)] {
				continue
			}
			seen[strings.ToLower(dn)] = true
			out = append(out, InstalledApp{Name: dn, Exe: ParseDisplayIconExe(expandEnv(icon))})
		}
	}
	for _, p := range uninstallKeys {
		add(registry.LOCAL_MACHINE, p)
	}
	if app.ServiceMode {
		if sid := InteractiveUserSID(); sid != "" {
			for _, p := range uninstallKeys {
				add(registry.USERS, sid+`\`+p)
			}
		}
	} else {
		for _, p := range uninstallKeys {
			add(registry.CURRENT_USER, p)
		}
	}
	return out
}

func expandEnv(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	src, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return s
	}
	n, err := windows.ExpandEnvironmentStrings(src, nil, 0)
	if err != nil || n == 0 {
		return s
	}
	dst := make([]uint16, n)
	if _, err := windows.ExpandEnvironmentStrings(src, &dst[0], n); err != nil {
		return s
	}
	return windows.UTF16ToString(dst)
}

// ---- network adapters (unfiltered) ----

// NetAdapters lists every adapter with its friendly name, description
// and up/down state. Unlike doh.adapters() it applies NO VPN filter —
// foreign-VPN detection needs to see the VPN adapters themselves (Р-5).
func NetAdapters() []AdapterInfo {
	var size uint32
	_ = windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_DNS_SERVER, 0, nil, &size)
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)
	aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
	if err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_DNS_SERVER, 0, aa, &size); err != nil {
		return nil
	}
	var out []AdapterInfo
	for a := aa; a != nil; a = a.Next {
		out = append(out, AdapterInfo{
			Name: windows.UTF16PtrToString(a.FriendlyName),
			Desc: windows.UTF16PtrToString(a.Description),
			Up:   a.OperStatus == windows.IfOperStatusUp,
		})
	}
	return out
}

// ---- services ----

// ListServices returns every service name registered in the SCM (the
// caller does the prefix matching — Р-6).
func ListServices() []string {
	m, err := mgr.Connect()
	if err != nil {
		return nil
	}
	defer m.Disconnect()
	names, err := m.ListServices()
	if err != nil {
		return nil
	}
	return names
}

// ServiceStopSelf asks the SCM to stop OUR OWN service and returns at
// once, without waiting for SERVICE_STOPPED (1.3.6, part C). The waiting
// ServiceStop is unusable from inside the service itself: the stop it
// waits for can only complete after this very process finishes handling
// the request that called it. The API handler answers first, then calls
// this from a delayed goroutine.
func ServiceStopSelf() error {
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
	_, err = s.Control(windows.SERVICE_CONTROL_STOP)
	return err
}

// ---- the interactive user ----

// InteractiveUserSID returns the SID string of the user who owns the
// shell (explorer.exe) in this session, or "" when it cannot be
// determined (nobody logged on, access denied). install() runs elevated
// and its HKCU may be the UAC confirmer's hive — per-user writes that
// must reach the actual desktop user go through this SID (Р-14).
func InteractiveUserSID() string {
	for _, pid := range Processes()["explorer.exe"] {
		if sid := processUserSID(pid); sid != "" {
			return sid
		}
	}
	return ""
}

func processUserSID(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return ""
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	if err != nil || u == nil || u.User.Sid == nil {
		return ""
	}
	return u.User.Sid.String()
}

// ---- tray logon entry (HKCU Run, through the right hive) ----

const (
	trayRunKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	trayRunValue = "ZapretManager"
)

// openRunKey opens the Run key of the INTERACTIVE user: under
// HKEY_USERS\<SID> when the SID resolves (the elevated install case),
// the process's own HKCU otherwise (the tray companion itself, which
// already runs as that user).
func openRunKey(access uint32) (registry.Key, error) {
	if sid := InteractiveUserSID(); sid != "" {
		return registry.OpenKey(registry.USERS, sid+`\`+trayRunKey, access)
	}
	return registry.OpenKey(registry.CURRENT_USER, trayRunKey, access)
}

// TrayRunSet writes the logon entry that raises the tray companion in
// service mode: "<installed exe>" tray.
func TrayRunSet(exe string) error {
	k, err := openRunKey(registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(trayRunValue, `"`+exe+`" tray`)
}

// TrayRunGet returns the current logon entry value ("" when the entry
// is absent). Read through the same hive openRunKey writes to, so the
// tray's «Автозапуск» state (1.3.10) is the machine's fact, not a
// settings flag.
func TrayRunGet() (string, error) {
	k, err := openRunKey(registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue(trayRunValue)
	if err == registry.ErrNotExist {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return v, nil
}

// TrayRunSetHost writes the logon entry that raises the tray-mode HOST
// itself: a no-arg launch of the installed exe resolves to the console
// host. Same key and value name as the companion entry — the host mode
// decides which form is live; install() and the tray toggle keep
// exactly one form in place.
func TrayRunSetHost(exe string) error {
	k, err := openRunKey(registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(trayRunValue, `"`+exe+`"`)
}

// TrayRunRemove deletes the logon entry (console mode, uninstall).
func TrayRunRemove() error {
	k, err := openRunKey(registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(trayRunValue); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

// TrayRunEnsureSelf is the companion's own safety net (Р-14): running as
// the interactive user, it checks its OWN HKCU Run entry and rewrites it
// when missing or stale — covering installs whose elevated write could
// not resolve the user's SID.
func TrayRunEnsureSelf(exe string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, trayRunKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	want := `"` + exe + `" tray`
	if got, _, err := k.GetStringValue(trayRunValue); err == nil && got == want {
		return
	}
	_ = k.SetStringValue(trayRunValue, want)
}

// ---- live TCP endpoints of given processes ----

var iphlpapi = windows.NewLazySystemDLL("iphlpapi.dll")

// ConnEndpoints returns the public remote IPv4 addresses of ESTABLISHED
// TCP connections owned by pids (GetExtendedTcpTable, owner-pid view).
// UDP is deliberately not read: the Windows UDP table carries only local
// sockets, no remote addresses exist to collect (Р-3 — the honest limit;
// UDP-based VPNs are covered by the process rule, not by addresses).
func ConnEndpoints(pids []int) []string {
	if len(pids) == 0 {
		return nil
	}
	set := map[uint32]bool{}
	for _, p := range pids {
		set[uint32(p)] = true
	}
	proc := iphlpapi.NewProc("GetExtendedTcpTable")
	var size uint32
	r, _, _ := proc.Call(0, uintptr(unsafe.Pointer(&size)), 1, windows.AF_INET, 5 /* TCP_TABLE_OWNER_PID_ALL */, 0)
	if r != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || size == 0 {
		return nil
	}
	buf := make([]byte, size)
	r, _, _ = proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 1, windows.AF_INET, 5, 0)
	if r != 0 || len(buf) < 4 {
		return nil
	}
	n := int(uint32(buf[0]) | uint32(buf[1])<<8 | uint32(buf[2])<<16 | uint32(buf[3])<<24)
	const rowSize = 24 // MIB_TCPROW_OWNER_PID
	seen := map[string]bool{}
	var out []string
	for i := 0; i < n; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := buf[off:]
		u32 := func(j int) uint32 {
			return uint32(row[j]) | uint32(row[j+1])<<8 | uint32(row[j+2])<<16 | uint32(row[j+3])<<24
		}
		state, remote, pid := u32(0), u32(12), u32(20)
		if state != 5 /* MIB_TCP_STATE_ESTABLISHED */ || !set[pid] || remote == 0 {
			continue
		}
		ip := ipv4String(remote)
		if ip != "" && !seen[ip] {
			seen[ip] = true
			out = append(out, ip)
		}
	}
	return out
}

// ipv4String renders a Winsock in_addr: the first octet is the first
// byte in memory, which is the low byte of the little-endian DWORD.
func ipv4String(v uint32) string {
	return net.IPv4(byte(v), byte(v>>8), byte(v>>16), byte(v>>24)).String()
}
