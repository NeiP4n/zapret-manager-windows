package osx

import (
	"strings"
	"testing"
)

func TestDefenderAddScript(t *testing.T) {
	s := DefenderAddScript(`C:\ProgramData\ZapretManager`)
	if s != `Add-MpPreference -ExclusionPath 'C:\ProgramData\ZapretManager'` {
		t.Fatalf("скрипт исключения: %q", s)
	}
	if q := DefenderAddScript(`C:\a'b`); !strings.Contains(q, `'C:\a''b'`) {
		t.Fatalf("кавычка не экранирована: %q", q)
	}
}

func TestParseDefenderExclusions(t *testing.T) {
	got := ParseDefenderExclusions("  C:\\A \n\nC:\\B\n   \n")
	if len(got) != 2 || got[0] != `C:\A` || got[1] != `C:\B` {
		t.Fatalf("разбор списка: %q", got)
	}
}

func TestDefenderExcludes(t *testing.T) {
	list := []string{`c:\programdata\zapretmanager\`, `D:\Other`}
	if !DefenderExcludes(list, `C:\ProgramData\ZapretManager`) {
		t.Fatal("папка не найдена в списке (регистр/слэш)")
	}
	if DefenderExcludes(list, `C:\ProgramData\Other`) {
		t.Fatal("чужая папка найдена в списке")
	}
}
