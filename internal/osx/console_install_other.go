//go:build !windows

package osx

import "errors"

func InstallConsoleExecutable(payload []byte) (string, error) {
	return "", errors.New("Windows is required to install the console")
}

func ConsoleInstallStatus(payload []byte) (string, bool, error) {
	return "", false, errors.New("Windows is required to inspect the console")
}

// Build-only/dev stubs never alter PATH.
func ConsoleReleaseInstallStatus(want [32]byte) (string, bool, error) {
	return "", false, errors.New("Windows is required to inspect the console")
}
func ConfirmOwnedConsolePath(dir string, add, rollback func() error) error {
	return errors.New("Windows is required to update PATH")
}
func UninstallOwnedConsole() error { return nil }
func RemoveExactOwnedConsolePath(dir string) error {
	return errors.New("Windows is required to update PATH")
}
