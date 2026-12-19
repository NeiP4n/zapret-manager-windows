package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/zapretmanager/zmwin/internal/cli"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// Set only at link time for the optional Windows console-subsystem executable.
var consoleEntry string

func invocationCommand(raw, entry string) (string, bool) {
	cmd := strings.ToLower(strings.TrimLeft(raw, "-/"))
	if entry == "" {
		return cmd, true
	}
	if cmd == "" {
		cmd = "help"
	}
	switch cmd {
	case "status", "components", "jobs", "version", "help", "h", "?":
		return cmd, true
	default:
		return "", false
	}
}

func companionControl(cmd string, args []string) int {
	if cmd == "help" || cmd == "h" || cmd == "?" || cmd == "version" {
		return -1
	}
	if len(args) > 1 || (len(args) == 1 && args[0] != "--json") {
		fmt.Fprintln(os.Stderr, "Допустим только необязательный аргумент --json")
		return 2
	}
	if !osx.IsAdmin() {
		fmt.Fprintln(os.Stderr, "Откройте PowerShell или cmd от имени администратора. Автоматического повышения прав нет.")
		return 1
	}
	if err := cli.QueryConsole(cmd, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

const companionUsage = "Zapret Manager: доступ из консоли\n" +
	"  status --json       состояние панели\n" +
	"  components --json   состояние компонентов\n" +
	"  jobs --json         число выполняющихся операций\n" +
	"  version             версия\n" +
	"Включите «Доступ из консоли» в разделе «Система → Консоль».\n" +
	"Команды чтения выполняются локально из терминала администратора."
