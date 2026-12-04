package osx

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Icon-cache refresh (1.3.16). The shortcut was always right
// (IconLocation = "<exe>,0") and since 1.3.7 the exe carries its
// icon — yet users who UPDATED through the panel kept the generic
// placeholder, on Windows 10 above all: the exe's path never
// changes, and the shell's icon cache (iconcache_*.db, notoriously
// sticky on Win10) remembers that exact path as "generic" from the
// pre-1.3.7 era. Nothing told the shell the file's art had changed.
// The fix is to tell it: SHChangeNotify for the exe path, once per
// version, from a process that lives in the user's session (the
// tray) — plus an unconditional notify from install(), which runs
// in that session too.

// SHChangeNotify event and flag ids (shell32). Named once, here.
const (
	shcneUpdateItem   = 0x00002000 // SHCNE_UPDATEITEM: one file changed
	shcneAssocChanged = 0x08000000 // SHCNE_ASSOCCHANGED: associations changed
	shcnfPathW        = 0x0005     // SHCNF_PATHW: dwItem1 is a wide path
	shcnfFlush        = 0x1000     // SHCNF_FLUSH: do not return until delivered
)

var (
	dllShell32         = windows.NewLazySystemDLL("shell32.dll")
	procSHChangeNotify = dllShell32.NewProc("SHChangeNotify")
)

// The once-per-version marker lives in the interactive user's hive:
// HKCU of whoever runs this — under elevation that may be the UAC
// confirmer's hive, so the key is opened through HKEY_USERS\<SID>
// when the shell owner resolves (the openRunKey pattern, Р-14).
const (
	iconCacheRegKey   = `Software\ZapretManager`
	iconCacheRegValue = "IconCacheVersion"
)

func openIconCacheKey(access uint32) (registry.Key, error) {
	if sid := InteractiveUserSID(); sid != "" {
		k, _, err := registry.CreateKey(registry.USERS, sid+`\`+iconCacheRegKey, access)
		return k, err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, iconCacheRegKey, access)
	return k, err
}

// NotifyIconRefresh tells the shell that exePath's icon changed and
// flushes the notification, so Explorer re-reads the art instead of
// serving the cached placeholder. Safe to call repeatedly.
func NotifyIconRefresh(exePath string) {
	if exePath != "" {
		if p, err := windows.UTF16PtrFromString(exePath); err == nil {
			procSHChangeNotify.Call(shcneUpdateItem, shcnfPathW|shcnfFlush,
				uintptr(unsafe.Pointer(p)), 0)
		}
	}
	procSHChangeNotify.Call(shcneAssocChanged, shcnfFlush, 0, 0)
}

// RefreshIconCacheOnce is NotifyIconRefresh gated by the per-user
// version marker: the first user-session process of a NEW version
// refreshes the cache and records the version; later starts of the
// same version do nothing. Returns true when it refreshed.
func RefreshIconCacheOnce(exePath, version string) bool {
	if version == "" || iconCacheMarkedVersion() == version {
		return false
	}
	NotifyIconRefresh(exePath)
	markIconCacheVersion(version)
	return true
}

func iconCacheMarkedVersion() string {
	k, err := openIconCacheKey(registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(iconCacheRegValue)
	if err != nil {
		return ""
	}
	return v
}

func markIconCacheVersion(version string) {
	k, err := openIconCacheKey(registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.SetStringValue(iconCacheRegValue, version)
}
