package routing

import (
	"sort"
	"strings"

	"github.com/zapretmanager/zmwin/internal/osx"
)

// The app picker data (1.3.6, part A): the panel asks once per picker
// opening; running programs come fresh from the OS, installed ones from
// the Uninstall registry. The picker only reads and writes bucket LINES
// through the existing vpn_buckets save — this type is display data.

type AppRunning struct {
	Exe  string `json:"exe"`
	Path string `json:"path,omitempty"` // "" when Windows denies it (shown by name, Р-8)
	PIDs int    `json:"pids"`
}

type AppInstalled struct {
	Name string `json:"name"`
	Exe  string `json:"exe,omitempty"` // "" = no exe derivable: shown greyed out (A2)
}

type AppsInfo struct {
	Running   []AppRunning   `json:"running"`
	Installed []AppInstalled `json:"installed"`
}

// AppsList assembles the picker's two sections.
func AppsList() AppsInfo {
	info := AppsInfo{Running: []AppRunning{}, Installed: []AppInstalled{}}
	procs := osx.AppProcesses()
	names := make([]string, 0, len(procs))
	for exe := range procs {
		names = append(names, exe)
	}
	sort.Strings(names)
	for _, exe := range names {
		ap := procs[exe]
		info.Running = append(info.Running, AppRunning{Exe: exe, Path: ap.Path, PIDs: len(ap.PIDs)})
	}
	inst := osx.InstalledApps()
	sort.Slice(inst, func(i, j int) bool {
		return strings.ToLower(inst[i].Name) < strings.ToLower(inst[j].Name)
	})
	for _, a := range inst {
		info.Installed = append(info.Installed, AppInstalled{Name: a.Name, Exe: a.Exe})
	}
	return info
}
