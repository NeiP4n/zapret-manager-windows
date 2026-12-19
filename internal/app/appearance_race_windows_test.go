//go:build windows

package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Y06: a junction that appears after the path check must never redirect an
// appearance write to a file outside Base.
func TestAppearanceY06SwappedAncestorAfterGuard(t *testing.T) {
	backupReviewFixture(t)
	inside := P("state", "switch")
	moved := P("state", "switch-old")
	outside := t.TempDir()
	if err := os.MkdirAll(inside, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(inside, "prefs.json")
	if err := os.WriteFile(target, []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "prefs.json"), []byte("outside-sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	old := appearanceBeforeHandleOperation
	triggered := false
	appearanceBeforeHandleOperation = func(p string) {
		if p != target {
			return
		}
		triggered = true
		if err := os.Rename(inside, moved); err != nil {
			t.Fatalf("cannot stage rename: %v", err)
		}
		out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", inside, outside).CombinedOutput()
		if err != nil {
			t.Fatalf("cannot stage junction: %v %s", err, out)
		}
	}
	t.Cleanup(func() { appearanceBeforeHandleOperation = old })
	if err := atomicAppearanceWrite(target, []byte("new"), 0600); err == nil {
		t.Fatal("write followed junction after guard")
	}
	if !triggered {
		t.Fatal("deterministic race hook never ran")
	}
	outsideData, err := os.ReadFile(filepath.Join(outside, "prefs.json"))
	if err != nil || !bytes.Equal(outsideData, []byte("outside-sentinel")) {
		t.Fatalf("outside path changed: %q %v", outsideData, err)
	}
	original, err := os.ReadFile(filepath.Join(moved, "prefs.json"))
	if err != nil || !bytes.Equal(original, []byte("before")) {
		t.Fatalf("original dir changed: %q %v", original, err)
	}
}

func TestAppearanceY06AncestorSwapAfterParentHandleOpened(t *testing.T) {
	backupReviewFixture(t)
	inside := P("state", "anchored")
	moved := P("state", "anchored-original")
	outside := t.TempDir()
	if err := os.MkdirAll(inside, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(inside, "prefs.json")
	if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "prefs.json"), []byte("outside-sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	old := appearanceBeforeAnchoredRename
	staged := false
	swapped := false
	var blocked error
	appearanceBeforeAnchoredRename = func(p string) {
		if p != target {
			return
		}
		staged = true
		if err := os.Rename(inside, moved); err != nil {
            if !os.IsPermission(err) {t.Fatalf("unexpected rename error: %v",err)}
            blocked=err
            return // Windows can pin the opened directory against renaming.
        }
        swapped=true
		out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", inside, outside).CombinedOutput()
		if err != nil {
			t.Fatalf("failed to replace directory with junction: %v %s", err, out)
		}
	}
	t.Cleanup(func() { appearanceBeforeAnchoredRename = old })
	err := atomicAppearanceWrite(target, []byte("new"), 0600)
	if !staged {
		t.Fatal("native rename race barrier not reached")
	}
	data, e := os.ReadFile(filepath.Join(outside, "prefs.json"))
	if e != nil || !bytes.Equal(data, []byte("outside-sentinel")) {
		t.Fatalf("outside path affected by native rename: %q %v", data, e)
	}
	checkDir:=moved
    if !swapped {
        if blocked==nil {t.Fatal("no post-handle rename attempt recorded")}
        t.Logf("Windows refused ancestor rename while native handles open: %v",blocked)
        checkDir=inside
    }
    committed, e := os.ReadFile(filepath.Join(checkDir, "prefs.json"))
	if e != nil {
		t.Fatal(e)
	}
	if err == nil && !bytes.Equal(committed, []byte("new")) {
		t.Fatalf("successful native rename did not target held original directory: %q", committed)
	}
	if err != nil && !bytes.Equal(committed, []byte("original")) {
		t.Fatalf("failed native rename modified original directory: %q, err=%v", committed, err)
	}
}