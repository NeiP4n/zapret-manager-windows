//go:build !windows

package web

import "errors"

type machineConsolePath struct {
	value   string
	kind    uint32
	existed bool
}

func readMachineConsolePath() (machineConsolePath, error) {
	return machineConsolePath{}, errors.New("Windows only")
}
func addMachineConsolePath(machineConsolePath, string) error { return errors.New("Windows only") }
func readUserConsolePath() (machineConsolePath, error) {
	return machineConsolePath{}, errors.New("Windows only")
}
func addUserConsolePath(machineConsolePath, string) error    { return errors.New("Windows only") }
func removeUserConsolePath(machineConsolePath, string) error { return errors.New("Windows only") }
func consoleUserSessionAllowed() error                       { return errors.New("Windows only") }
func expandConsoleEnvironment(s string) string               { return s }
