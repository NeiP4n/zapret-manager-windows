//go:build windows

package awg

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Only synthetic bytes and directories are touched. This independent ACL
// reader does not depend on the production security policy implementation.
func aclFixtureUser(t *testing.T) string {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return u.User.Sid.String()
}
func setACLFixture(t *testing.T, path, dacl string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(dacl)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}
func broadACLFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	u := aclFixtureUser(t)
	s := "D:P(A;OICI;FA;;;" + u + ")(A;OICI;GR;;;WD)(A;OICI;GR;;;BU)"
	if u != "S-1-5-18" {
		s += "(A;OICI;FA;;;SY)"
	}
	setACLFixture(t, dir, s)
	return dir, u
}
func restrictedACLFixture(t *testing.T, dir, user string) string {
	t.Helper()
	path := filepath.Join(dir, "warp.conf")
	if err := os.WriteFile(path, []byte("synthetic old bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := "D:P(A;;FA;;;" + user + ")"
	if user != "S-1-5-18" {
		d += "(A;;FR;;;SY)"
	}
	setACLFixture(t, path, d)
	return path
}
func independentACL(t *testing.T, path string) (owner, group string, protected bool, entries []string) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.GROUP_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	own, _, err := sd.Owner()
	if err != nil {
		t.Fatal(err)
	}
	grp, _, err := sd.Group()
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatalf("DACL failed: %v", err)
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var a *windows.ACCESS_ALLOWED_ACE
		if err = windows.GetAce(dacl, i, &a); err != nil {
			t.Fatal(err)
		}
		sid := (*windows.SID)(unsafe.Pointer(&a.SidStart))
		entries = append(entries, fmt.Sprintf("%d:%d:%x:%s", a.Header.AceType, a.Header.AceFlags&^windows.INHERITED_ACE, a.Mask, sid.String()))
	}
	return own.String(), grp.String(), control&windows.SE_DACL_PROTECTED != 0, entries
}
func assertRestrictedACL(t *testing.T, path, user string) {
	t.Helper()
	_, _, protected, entries := independentACL(t, path)
	if !protected {
		t.Fatal("DACL is not protected from inheritance")
	}
	for _, e := range entries {
		if len(e) > 2 && e[:2] == "0:" {
			if !(endsWithSID(e, user) || endsWithSID(e, "S-1-5-18") || endsWithSID(e, "S-1-5-32-544")) {
				t.Fatal("unexpected allowed principal on synthetic file")
			}
		}
	}
}
func endsWithSID(s, id string) bool { return len(s) > len(id) && s[len(s)-len(id)-1:] == ":"+id }
func TestWarpACLReplacementPreservesRestricted(t *testing.T) {
	dir, u := broadACLFixture(t)
	path := restrictedACLFixture(t, dir, u)
	owner, group, _, before := independentACL(t, path)
	if err := writeWarpFile(path, warpFile{true, []byte("synthetic replacement")}); err != nil {
		t.Fatal(err)
	}
	gotOwner, gotGroup, protected, after := independentACL(t, path)
	if !protected || owner != gotOwner || group != gotGroup || !reflect.DeepEqual(before, after) {
		t.Fatal("atomic replacement changed source ACL/owner or inherited broad rights")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "synthetic replacement" {
		t.Fatal("unexpected replacement bytes")
	}
}
func TestWarpACLTempPrivate(t *testing.T) {
	dir, u := broadACLFixture(t)
	path, err := privateWarpTemp(dir, ".warp-rollback-*.bak", []byte("synthetic backup"))
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	assertRestrictedACL(t, path, u)
}
func TestWarpACLRejectPermissiveSource(t *testing.T) {
	dir, _ := broadACLFixture(t)
	path := filepath.Join(dir, "warp.conf")
	if err := os.WriteFile(path, []byte("synthetic original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeWarpFile(path, warpFile{true, []byte("replacement must not be written")}); err == nil {
		t.Fatal("permissive source was accepted")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "synthetic original" {
		t.Fatal("permissive source mutated despite fail-closed contract")
	}
}
