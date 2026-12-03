package zapret

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------- crashError: факты вместо пустого двоеточия ----------

func TestCrashErrorCodeAndTail(t *testing.T) {
	code := 1
	s := crashError("winws2", crashFacts{
		ExitCode: &code,
		Tail:     []string{"winws2: cannot load zapret-lib.lua", "bad argument #1"},
		ExeName:  "winws2.exe",
	})
	if !strings.HasPrefix(s, "winws2 завершился сразу после запуска.") {
		t.Fatalf("нет заголовка: %q", s)
	}
	if !strings.Contains(s, "Код выхода: 1.") {
		t.Fatalf("нет кода выхода: %q", s)
	}
	if !strings.Contains(s, "cannot load zapret-lib.lua") || !strings.Contains(s, "bad argument #1") {
		t.Fatalf("нет хвоста вывода: %q", s)
	}
}

func TestCrashErrorEmptyTail(t *testing.T) {
	code := 0
	s := crashError("winws", crashFacts{ExitCode: &code, ExeName: "winws.exe"})
	if !strings.Contains(s, "Код выхода: 0.") || !strings.Contains(s, "Вывод процесса пуст") {
		t.Fatalf("пустой вывод не объяснён: %q", s)
	}
}

func TestCrashErrorExeGone(t *testing.T) {
	code := 225
	s := crashError("winws2", crashFacts{ExitCode: &code, ExeName: "winws2.exe", ExeGone: true})
	if !strings.Contains(s, "winws2.exe исчез") || !strings.Contains(s, "Защитник Windows") {
		t.Fatalf("исчезнувший exe не объяснён: %q", s)
	}
	if !strings.Contains(s, "Разрешить в Защитнике и повторить") {
		t.Fatalf("нет указания на кнопку-исключение: %q", s)
	}
}

func TestCrashErrorLastErrFallback(t *testing.T) {
	s := crashError("winws", crashFacts{LastErr: "exit status 2", ExeName: "winws.exe"})
	if !strings.Contains(s, "exit status 2") {
		t.Fatalf("нет текста завершения: %q", s)
	}
}

func TestCrashTailTruncates(t *testing.T) {
	var lines []string
	for i := 0; i < 20; i++ {
		lines = append(lines, strings.Repeat("x", 100))
	}
	s := crashError("winws", crashFacts{Tail: lines, ExeName: "winws.exe"})
	if len(s) > crashTailLimit+200 {
		t.Fatalf("хвост не обрезан: %d символов", len(s))
	}
}

// ---------- defenderBlockedErr: распознавание блокировки Защитником ----------

func TestDefenderBlockedErr(t *testing.T) {
	// Точный текст живой ошибки пользователя (установка zapret, распаковка).
	userErr := fmt.Errorf("ошибка распаковки: open C:\\ProgramData\\ZapretManager\\tmp\\zapret.zip: Operation did not complete successfully because the file contains a virus or potentially unwanted software")
	if !defenderBlockedErr(userErr) {
		t.Fatal("ошибка пользователя не распознана")
	}
	if !defenderBlockedErr(fmt.Errorf("open file: %w", syscall.Errno(225))) {
		t.Fatal("errno 225 не распознан")
	}
	ru := errors.New("операция не завершилась успешно, так как файл содержит вирус или потенциально нежелательное программное обеспечение")
	if !defenderBlockedErr(ru) {
		t.Fatal("русский текст 225 не распознан")
	}
	denied := fmt.Errorf("open %s: access is denied", filepath.Join(app.Base, "tmp", "zapret.zip"))
	if !defenderBlockedErr(denied) {
		t.Fatal("отказ в доступе внутри папки программы не распознан")
	}
	if defenderBlockedErr(errors.New(`open C:\Windows\system32\drivers\etc\hosts: access is denied`)) {
		t.Fatal("чужой отказ в доступе принят за Защитника")
	}
	if defenderBlockedErr(errors.New("dial tcp 140.82.121.4:443: connect: connection refused")) {
		t.Fatal("сетевая ошибка принята за Защитника")
	}
	if defenderBlockedErr(nil) {
		t.Fatal("nil принят за Защитника")
	}
}

// ---------- defenderEnsure: добавить + проверить, исполнители подменены ----------

func swapDefender(t *testing.T, add func(context.Context, string) error, list func(context.Context) ([]string, error)) {
	t.Helper()
	oa, ol := defenderAdd, defenderList
	defenderAdd, defenderList = add, list
	t.Cleanup(func() { defenderAdd, defenderList = oa, ol })
}

func TestDefenderEnsureOK(t *testing.T) {
	swapDefender(t,
		func(context.Context, string) error { return nil },
		func(context.Context) ([]string, error) { return []string{app.Base + `\`}, nil })
	if err := defenderEnsure(context.Background()); err != nil {
		t.Fatalf("ensure упал на хороших моках: %v", err)
	}
}

func TestDefenderEnsureAddFails(t *testing.T) {
	swapDefender(t,
		func(context.Context, string) error { return errors.New("Access denied") },
		func(context.Context) ([]string, error) { return nil, nil })
	err := defenderEnsure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "вручную") || !strings.Contains(err.Error(), "README") {
		t.Fatalf("нет честной ошибки с ручной инструкцией: %v", err)
	}
}

func TestDefenderEnsureNotApplied(t *testing.T) {
	swapDefender(t,
		func(context.Context, string) error { return nil },
		func(context.Context) ([]string, error) { return []string{`C:\Something\Else`}, nil })
	err := defenderEnsure(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Tamper Protection") {
		t.Fatalf("нет объяснения про неприменившееся исключение: %v", err)
	}
}

func TestDefenderFlagRoundtrip(t *testing.T) {
	setDefenderFlag("zapret", true)
	if !DefenderBlocked() {
		t.Fatal("флаг zapret не встал")
	}
	setDefenderFlag("zapret", false)
	if DefenderBlocked() {
		t.Fatal("флаг zapret не снялся")
	}
}

// ---------- build2Args: только опции, которые знает winws2 v1.0.8 ----------

// winws2Opts108 — длинные опции winws2 из официального релиза bol-van/zapret2
// v1.0.8 (строки winws2.exe; сверка в духе П4). Голых "wf-tcp"/"wf-udp" в
// наборе сознательно нет: в бинаре они встречаются только как фрагменты
// справки семейства -in/-out, а живой winws2 отвечает на них
// "ambiguous option -- wf-tcp" и сразу завершается (проверено на машине
// пользователя, 2026-12-03).
var winws2Opts108 = func() map[string]bool {
	m := map[string]bool{}
	for _, o := range strings.Fields("blob chdir comment cookie ctrack-disable ctrack-timeouts daemon debug dry-run " +
		"filter-icmp filter-ipp filter-l3 filter-l7 filter-tcp filter-udp hostlist hostlist-auto hostlist-auto-debug " +
		"hostlist-auto-fail-threshold hostlist-auto-fail-time hostlist-auto-incoming-maxseq hostlist-auto-retrans-maxseq " +
		"hostlist-auto-retrans-reset hostlist-auto-retrans-threshold hostlist-auto-udp-in hostlist-auto-udp-out " +
		"hostlist-domains hostlist-exclude hostlist-exclude-domains import in-range intercept ipcache-hostname " +
		"ipcache-lifetime ipset ipset-exclude ipset-exclude-ip ipset-ip lua-desync lua-gc lua-init name new nlm-filter " +
		"nlm-filter-neg nlm-list out-range payload payload-disable pidfile reasm-disable server skip ssid-filter " +
		"ssid-filter-neg template version wf-dup-check wf-filter-lan wf-filter-loopback wf-icmp-in wf-icmp-out wf-iface " +
		"wf-ipp-in wf-ipp-out wf-l3 wf-priority wf-raw wf-raw-filter wf-raw-part wf-save wf-tcp-empty wf-tcp-in " +
		"wf-tcp-out wf-udp-in wf-udp-out writable") {
		m[o] = true
	}
	return m
}()

func TestBuild2ArgsWinws2Options(t *testing.T) {
	p7State(t)
	if err := app.WriteText(body2Path(), strings.Join(default2Opt, "\n")+"\n"); err != nil {
		t.Fatal(err)
	}
	if err := ports2KV.Save(&Ports2{TCP: "80,443", UDP: "443", Manual: true}); err != nil {
		t.Fatal(err)
	}
	app.Update(func(s *app.Settings) { s.DisableIPv6 = true })
	args, err := build2Args()
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--wf-tcp-out=80,443", "--wf-udp-out=443", "--wf-l3=ipv4"} {
		if !strings.Contains(joined, want) {
			t.Errorf("нет аргумента %s в %v", want, args)
		}
	}
	for _, a := range args {
		if strings.HasPrefix(a, "--wf-tcp=") || strings.HasPrefix(a, "--wf-udp=") {
			t.Errorf("голое имя опции nfqws1 в аргументах zapret2: %s", a)
			continue
		}
		if !strings.HasPrefix(a, "--") {
			t.Errorf("аргумент без префикса опции: %q", a)
			continue
		}
		name := strings.SplitN(strings.TrimPrefix(a, "--"), "=", 2)[0]
		if !winws2Opts108[name] {
			t.Errorf("опция --%s не входит в набор winws2 v1.0.8", name)
		}
	}
}
