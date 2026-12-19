//go:build windows

package osx

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleInstallACLFixtures(t *testing.T) {
	for _, tt := range []struct {
		name, sddl              string
		dir, protected, vol, ok bool
	}{
		{"exact", consoleInstallSDDL, true, true, false, true},
		{"inherited", "O:BAG:BAD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)", true, true, false, false},
		{"writable", "O:BAG:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;GWGRGX;;;BU)", true, true, false, false},
		{"deletable ancestor", "O:BAG:BAD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200e9;;;BU)", true, false, false, false},
		{"volume create only", "O:BAG:BAD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200af;;;BU)", true, false, true, true},
		{"programdata inherited container write", "O:BAG:BAD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)(A;;0x1201bf;;;BU)", true, false, false, true},
		{"inherited file write", "O:BAG:BAD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)(A;;0x1201bf;;;BU)", false, false, false, false},
		{"named account full volume access", "O:BAG:BAD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;S-1-5-21-1-2-3-1003)", true, false, true, false},
		{"volume delete child", "O:BAG:BAD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200ef;;;BU)", true, false, true, false},
		{"user owner", "O:BUG:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)", true, true, false, false},
		{"null", "O:BAG:BAD:NO_ACCESS_CONTROL", true, true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(tt.sddl)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkConsoleInstallACL(sd, tt.dir, tt.protected, tt.vol); (err == nil) != tt.ok {
				t.Fatalf("validation mismatch: %v", err)
			}
		})
	}
}
func TestConsoleInstallTempACL(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("temp ACL fixture requires elevated token to assign Builtin Administrators owner")
	}
	p := filepath.Join(t.TempDir(), "acl-only")
	wide, _ := windows.UTF16PtrFromString(p)
	sa, err := consoleInstallSecurity()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.CreateDirectory(wide, sa); err != nil {
		t.Fatal(err)
	}
	h, err := openConsoleInstallObject(p, true, true, false)
	if err != nil {
		t.Fatal(err)
	}
	windows.CloseHandle(h)
}

func TestConsoleInstallRejectsHardLinkedFile(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "one.exe")
	linked := filepath.Join(dir, "linked.exe")
	if err := os.WriteFile(original, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(original, linked); err != nil {
		t.Skipf("hard-link fixture unavailable: %v", err)
	}
	h, err := openConsoleInstallObject(linked, false, true, false)
	if err == nil {
		windows.CloseHandle(h)
		t.Fatal("hard link accepted")
	}
	if !strings.Contains(err.Error(), "linked executable") {
		t.Fatalf("expected hard-link rejection before ACL checks; got %v", err)
	}
}
