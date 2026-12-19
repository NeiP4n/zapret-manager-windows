//go:build windows

package web

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestAppearanceY06PresetFinishDirectorySwapFailsClosed(t *testing.T) {
	presetFixture(t)
	_, dir, err := findStylePreset("Test C")
	if err != nil {
		t.Fatal(err)
	}
	moved := dir + "-old"
	outside := t.TempDir()
	keep := filepath.Join(outside, "do-not-delete.txt")
	if err := os.WriteFile(keep, []byte("external-sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	old := removePresetDirectory
	reached := false
	removePresetDirectory = func(p string) error {
		if p != dir {
			t.Fatalf("finish hook called with wrong preset directory: %q", p)
		}
		reached = true
		// The files and marker were already changed; race the final directory
		// removal by replacing the empty preset directory with a junction.
		if err := os.Rename(dir, moved); err != nil {
			t.Fatalf("cannot stage actual finish-hook swap: %v", err)
		}
		out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", dir, outside).CombinedOutput()
		if err != nil {
			t.Fatalf("cannot stage junction: %v %s", err, out)
		}
		return app.RemoveAppearanceDir(p)
	}
	t.Cleanup(func() { removePresetDirectory = old })
	err = deleteStylePreset("Test C")
	var recovery *app.RecoveryRequiredError
	if !reached || !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("finish-hook should fail and require recovery, reached=%v err=%v", reached, err)
	}
	data, e := os.ReadFile(keep)
	if e != nil || !bytes.Equal(data, []byte("external-sentinel")) {
		t.Fatalf("finish removed external target: %q %v", data, e)
	}
	if fi, e := os.Stat(moved); e != nil || !fi.IsDir() {
		t.Fatalf("original preset directory removed unsafely: %v", e)
	}
	if filepath.Dir(recovery.RecoveryPath) != app.P("appearance-recovery-failsafe") {
		t.Fatalf("finish-hook rollback returned unchecked recovery parent: %s", recovery.RecoveryPath)
	}
	snapshot, e := os.ReadFile(recovery.RecoveryPath)
	if e != nil || !bytes.Contains(snapshot, []byte("\"Files\"")) {
		t.Fatalf("presets rollback lost recovery snapshot bytes: %v", e)
	}
}
