//go:build windows

package web

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestConsoleUserLocalFixture(t *testing.T) {
	home := t.TempDir()
	if _, e := consoleLocalRoot(home, false); !errors.Is(e, os.ErrNotExist) {
		t.Fatalf("missing folder: %v", e)
	}
	root, e := consoleLocalRoot(home, true)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	body := []byte("fixture only")
	want := sha256.Sum256(body)
	if ok, e := consoleLocalVerified(root, want); ok || e != nil {
		t.Fatalf("absent: %t %v", ok, e)
	}
	if e = os.WriteFile(filepath.Join(consoleLocalDir(home), consoleUserFile), body, 0600); e != nil {
		t.Fatal(e)
	}
	if ok, e := consoleLocalVerified(root, want); !ok || e != nil {
		t.Fatalf("fixture verify: %t %v", ok, e)
	}
	if ok, e := consoleLocalVerified(root, sha256.Sum256([]byte("other"))); ok || e == nil {
		t.Fatal("mismatched content accepted")
	}
}

func TestConsoleUserDesktopReadonlySmoke(t *testing.T) {
	if os.Getenv("ZM_CONSOLE_DESKTOP_READONLY") != "1" {
		t.Skip("requires live interactive desktop token; no changes")
	}
	if e := withConsoleDesktopUser(func(home, sid string) error {
		var token windows.Token
		if e := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &token); e != nil {
			return e
		}
		defer token.Close()
		got, e := token.GetTokenUser()
		if e != nil {
			return e
		}
		elevated, e := consoleTokenIsElevated(token)
		if e != nil {
			return e
		}
		if elevated || got.User.Sid.String() != sid || !filepath.IsAbs(home) {
			t.Error("wrong desktop identity")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}
