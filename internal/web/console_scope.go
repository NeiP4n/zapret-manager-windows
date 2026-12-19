package web

import "errors"

func chooseConsoleInstallScope(machine consolePathOps, local func() consolePathOps) consolePathOps {
	if machine.preflight != nil {
		if _, _, err := machine.preflight(); err != nil {
			if user := local(); user.scope == "user" {
				return user
			}
		}
	}
	return machine
}

func consoleRequestedScope(opts consolePathOps, a Args) error {
	v, ok := a["scope"]
	if !ok && opts.scope != "user" {
		return nil
	}
	scope, ok := v.(string)
	want := opts.scope
	if want == "" {
		want = "machine"
	}
	if !ok || scope != want {
		return errors.New("Область установки изменилась. Откройте настройки заново.")
	}
	return nil
}
