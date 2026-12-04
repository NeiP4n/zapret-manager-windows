//go:build !windows

package osx

// Dev stubs for the 1.3.6 foreign-VPN / picker surface (Р-9: every new
// osx function gets its linux pair so GOOS=linux vet stays green).

func AppProcesses() map[string]AppProc  { return map[string]AppProc{} }
func InstalledApps() []InstalledApp     { return nil }
func NetAdapters() []AdapterInfo        { return nil }
func ListServices() []string            { return nil }
func ServiceStopSelf() error            { return nil }
func InteractiveUserSID() string        { return "" }
func TrayRunSet(string) error           { return nil }
func TrayRunSetHost(string) error       { return nil }
func TrayRunGet() (string, error)       { return "", nil }
func TrayRunRemove() error              { return nil }
func TrayRunEnsureSelf(string)          {}
func ConnEndpoints(pids []int) []string { return nil }

var _ = AppProc{}
