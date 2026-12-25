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

// The console is a read-only client. It never requests elevation or
// delegates output to another process; the caller owns the terminal.
func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, isAdmin, consoleclient.QueryConsole))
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
