package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/sys/windows"
)

func isAdmin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// elevateQuery starts an elevated copy (one UAC prompt) and prints its output
// in this console. The elevated copy writes to a temporary result file.
func elevateQuery(args []string) int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось определить путь к zmc.exe.")
		return 1
	}
	tmp, err := os.CreateTemp("", "zmc-*.txt")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось создать временный файл.")
		return 1
	}
	tmpPath := tmp.Name()
	tmp.Close()
	os.Remove(tmpPath)
	defer os.Remove(tmpPath)

	all := append([]string{"--elevated", tmpPath}, args...)
	quoted := make([]string, len(all))
	for i, a := range all {
		quoted[i] = `"` + strings.ReplaceAll(a, `"`, `\"`) + `"`
	}
	ps := fmt.Sprintf(`try { $p = Start-Process -FilePath %s -ArgumentList %s -Verb RunAs -PassThru -Wait -ErrorAction Stop; exit $p.ExitCode } catch { exit 1 }`,
		psQuote(exe), psQuote(strings.Join(quoted, " ")))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ps)
	runErr := cmd.Run()
	code := 0
	if runErr != nil {
		code = 1
		if ee, ok := runErr.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	if b, e := os.ReadFile(tmpPath); e == nil && len(b) > 0 {
		_, _ = os.Stdout.Write(b)
		return code
	}
	if code != 0 {
		fmt.Fprintln(os.Stderr, "Не удалось получить права администратора. Подтвердите запрос UAC или откройте терминал от имени администратора.")
	}
	return code
}
