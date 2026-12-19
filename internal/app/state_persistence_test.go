package app

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCheckedSettingsWriteFailure(t *testing.T) {
	useUIModeTestBase(t)
	if _, err := UpdateChecked(func(s *Settings) {
		s.UIMode = ""
		s.OnboardingPending = true
		s.XtremeBackup = []string{"old"}
	}); err != nil {
		t.Fatal(err)
	}
	before := S()
	onDisk, err := os.ReadFile(settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Dir(settingsPath())
	moved := stateDir + "-moved"
	if err := os.Rename(stateDir, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stateDir, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	block := stateDir
	if err := SetUIMode("simple"); err == nil {
		t.Fatal("SetUIMode reported success despite write failure")
	}
	if _, err := UpdateChecked(func(s *Settings) { s.XtremeBackup[0] = "changed" }); err == nil {
		t.Fatal("UpdateChecked reported success despite write failure")
	}
	if got := S(); !reflect.DeepEqual(got, before) || got.XtremeBackup[0] != "old" {
		t.Fatalf("failed write changed cached settings: %#v", got)
	}
	if got, err := os.ReadFile(filepath.Join(moved, "settings.json")); err != nil || !bytes.Equal(got, onDisk) {
		t.Fatalf("failed write changed disk: %v", err)
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(moved, stateDir); err != nil {
		t.Fatal(err)
	}
	ReloadSettings()
	if got := S(); !reflect.DeepEqual(got, before) {
		t.Fatalf("reload differs: %#v", got)
	}
	if err := SetUIMode("simple"); err != nil {
		t.Fatal(err)
	}
	ReloadSettings()
	if got := S(); got.UIMode != "simple" || got.OnboardingPending || got.XtremeBackup[0] != "old" {
		t.Fatalf("successful write did not persist: %#v", got)
	}
}

func TestInitializeUIModeWriteFailure(t *testing.T) {
	useUIModeTestBase(t)
	if err := os.WriteFile(filepath.Dir(settingsPath()), []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := InitializeUIMode(); err == nil {
		t.Fatal("initialization hid write failure")
	}
	if Exists(settingsPath()) {
		t.Fatal("settings unexpectedly persisted")
	}
}

func TestLegacyUpdateKeepsRuntimeStopOnWriteFailure(t *testing.T) {
	base := useUIModeTestBase(t)
	if err := os.Mkdir(filepath.Join(base, "logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateChecked(func(s *Settings) { s.DirectAll = false }); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Dir(settingsPath())
	moved := stateDir + "-moved"
	if err := os.Rename(stateDir, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stateDir, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = os.Remove(stateDir)
		_ = os.Rename(moved, stateDir)
	}()
	if got := Update(func(s *Settings) { s.DirectAll = true }); !got.DirectAll || !S().DirectAll {
		t.Fatal("legacy kill switch must still engage in memory")
	}
	if b, err := os.ReadFile(P("logs", "manager.log")); err != nil || !bytes.Contains(b, []byte("не удалось сохранить настройки")) {
		t.Fatalf("legacy failure was not logged: %v", err)
	}
	ReloadSettings()
	if S().DirectAll {
		t.Fatal("failed legacy write unexpectedly persisted")
	}
}
