package osx

import (
	"reflect"
	"testing"
)

// Package 1.3.4: parsing the stored BinaryPathName for the binPath check.
// The stored form quotes the exe only when it contains spaces.
func TestSplitBinPath(t *testing.T) {
	cases := []struct {
		in   string
		exe  string
		args []string
	}{
		{`"C:\ProgramData\ZapretManager\ZapretManager.exe" service`, `C:\ProgramData\ZapretManager\ZapretManager.exe`, []string{"service"}},
		{`C:\ProgramData\ZapretManager\ZapretManager.exe service`, `C:\ProgramData\ZapretManager\ZapretManager.exe`, []string{"service"}},
		{`"C:\My Apps\ZM\ZapretManager.exe" service`, `C:\My Apps\ZM\ZapretManager.exe`, []string{"service"}},
		{`C:\ZM\ZapretManager.exe`, `C:\ZM\ZapretManager.exe`, nil},
		{`"C:\ZM\ZapretManager.exe"`, `C:\ZM\ZapretManager.exe`, nil},
		{``, ``, nil},
	}
	for _, c := range cases {
		exe, args := SplitBinPath(c.in)
		if exe != c.exe || !reflect.DeepEqual(args, c.args) {
			t.Errorf("SplitBinPath(%q) = %q, %v — want %q, %v", c.in, exe, args, c.exe, c.args)
		}
	}
}
