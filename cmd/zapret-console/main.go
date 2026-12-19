package main

import (
	"fmt"
	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/consoleclient"
	"io"
	"os"
	"strings"
)

const usage = "Zapret Console\n  status [--json]\n  components [--json]\n  jobs [--json]\n  version\n\nВключите «Доступ из консоли» в разделе «Система → Консоль».\nКоманды чтения выполняются локально из терминала администратора.\n"

func main() {
	args := os.Args[1:]
	if len(args) >= 2 && args[0] == "--elevated" {
		os.Exit(runElevated(args[1], args[2:]))
	}
	if isQueryCommand(args) && !isAdmin() {
		os.Exit(elevateQuery(args))
	}
	os.Exit(run(args, os.Stdout, os.Stderr, isAdmin, consoleclient.QueryConsole))
}

func runElevated(path string, args []string) int {
	f, err := os.Create(path)
	if err != nil {
		return 1
	}
	defer f.Close()
	return run(args, f, f, isAdmin, consoleclient.QueryConsole)
}

func isQueryCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch strings.ToLower(strings.TrimLeft(args[0], "-/")) {
	case "status", "components", "jobs":
		return true
	default:
		return false
	}
}
func run(args []string, out, errOut io.Writer, admin func() bool, query func(string, io.Writer) error) int {
	cmd := "help"
	if len(args) > 0 {
		cmd = strings.ToLower(strings.TrimLeft(args[0], "-/"))
		args = args[1:]
	}
	switch cmd {
	case "help", "h", "?", "version":
		if len(args) != 0 {
			fmt.Fprintln(errOut, "Недопустимый аргумент")
			return 2
		}
		if cmd == "version" {
			fmt.Fprintln(out, app.Version)
		} else {
			fmt.Fprint(out, usage)
		}
		return 0
	case "status", "components", "jobs":
		if len(args) > 1 || (len(args) == 1 && args[0] != "--json") {
			fmt.Fprintln(errOut, "Допустим только необязательный аргумент --json")
			return 2
		}
		if !admin() {
			fmt.Fprintln(errOut, "Откройте PowerShell или cmd от имени администратора. Автоматического повышения прав нет.")
			return 1
		}
		if err := query(cmd, out); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		return 0
	default:
		fmt.Fprintln(errOut, "Неизвестная команда. Используйте --help.")
		return 2
	}
}
