//go:build windows

package awg

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWarpACLBeforeSecretAndRollbackSnapshot(t *testing.T) {
	dir, u := broadACLFixture(t)
	path := restrictedACLFixture(t, dir, u)
	original, err := readWarpFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := captureWarpACL(path, true)
	if err != nil {
		t.Fatal(err)
	}
	owner, group, _, before := independentACL(t, path)
	f, err := p.create(dir, ".warp-empty-*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	emptyPath := f.Name()
	// While the create handle is open (share mode 0), read security directly
	// from that handle. The file is empty and already protected.
	sd, err := windows.GetSecurityInfo(windows.Handle(f.Fd()), windows.SE_FILE_OBJECT, warpACLInfo)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil || info.Size() != 0 || p.verifyDescriptor(sd, true) != nil {
		f.Close()
		t.Fatal("DACL was not protected before first byte")
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(emptyPath)
	backup, err := privateWarpTempWithPolicy(dir, ".warp-rollback-*.bak", original.data, p)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(backup)
	a, b, c, d := independentACL(t, backup)
	if a != owner || b != group || !c || !reflect.DeepEqual(d, before) {
		t.Fatal("backup ACL not equal to source")
	}
	// A vanished destination must not lose the saved policy when restored.
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = writeWarpFileWithPolicy(path, original, p); err != nil {
		t.Fatal(err)
	}
	a, b, c, d = independentACL(t, path)
	if a != owner || b != group || !c || !reflect.DeepEqual(d, before) {
		t.Fatal("restored ACL not equal to source")
	}
	assertRestrictedACL(t, path, u)
}
func TestWarpACLRejectNullDACL(t *testing.T) {
	dir, _ := broadACLFixture(t)
	path := filepath.Join(dir, "null.conf")
	if err := os.WriteFile(path, []byte("synthetic"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := writeWarpFile(path, warpFile{true, []byte("must not write")}); err == nil {
		t.Fatal("NULL DACL accepted")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "synthetic" {
		t.Fatal("NULL ACL file mutated")
	}
}

func TestWarpACLInheritedRestrictedBecomesProtected(t *testing.T) {
	dir := t.TempDir()
	u := aclFixtureUser(t)
	s := "D:P(A;OICI;FA;;;" + u + ")"
	if u != "S-1-5-18" {
		s += "(A;OICI;FR;;;SY)"
	}
	setACLFixture(t, dir, s)
	path := filepath.Join(dir, "warp.conf")
	if err := os.WriteFile(path, []byte("synthetic old"), 0o600); err != nil {
		t.Fatal(err)
	}
	owner, group, _, before := independentACL(t, path)
	if err := writeWarpFile(path, warpFile{true, []byte("synthetic new")}); err != nil {
		t.Fatal(err)
	}
	a, b, c, d := independentACL(t, path)
	if a != owner || b != group || !c || !reflect.DeepEqual(d, before) {
		t.Fatal("restricted inherited ACEs not frozen without broadening")
	}
}
