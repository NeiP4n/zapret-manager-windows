package app

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func backupReviewFixture(t *testing.T) {
	t.Helper()
	oldBase := Base
	oldWriter := writeCreatedBackup
	Base = t.TempDir()
	ReloadSettings()
	t.Cleanup(func() { Base = oldBase; writeCreatedBackup = oldWriter; ReloadSettings() })
	if err := WriteFileAtomic(P("state", "settings.json"), []byte("{\"theme\":\"dark\"}")); err != nil {
		t.Fatal(err)
	}
}
func backupReviewZIP(t *testing.T, manifest []byte, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(manifest); err != nil {
		t.Fatal(err)
	}
	for name, b := range entries {
		f, err = w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
func TestBackupY02LegacyIncompleteDoesNotDelete(t *testing.T) {
	backupReviewFixture(t)
	extra := P("state", "keep.json")
	if err := WriteFileAtomic(extra, []byte("important")); err != nil {
		t.Fatal(err)
	}
	man := []byte("{\"format\":\"zm-backup\",\"ver\":1,\"files\":20,\"name\":\"legacy\"}")
	bk, err := ParseBackup(backupReviewZIP(t, man, map[string][]byte{"state/settings.json": []byte("{\"theme\":\"light\"}")}))
	if err != nil || bk.Complete() {
		t.Fatalf("legacy parse incomplete: %v", err)
	}
	for _, d := range bk.Diff() {
		if d.Status == "removed" {
			t.Fatalf("legacy must not advertise removal: %+v", d)
		}
	}
	if err = bk.Apply(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(extra); err != nil || string(b) != "important" {
		t.Fatalf("legacy deleted unrelated file: %q %v", b, err)
	}
	if S().Theme != "light" {
		t.Fatalf("legacy did not overlay theme: %q", S().Theme)
	}
}
func TestBackupY02VerifiedV2CompletenessAndHash(t *testing.T) {
	backupReviewFixture(t)
	info, err := CreateBackup("v2", false, "")
	if err != nil {
		t.Fatal(err)
	}
	bk, err := ReadStoredBackup(info.File)
	if err != nil || !bk.Complete() {
		t.Fatalf("generated backup not complete: %v", err)
	}
	a := []byte("{\"format\":\"zm-backup\",\"ver\":2,\"files\":2,\"entries\":[{\"path\":\"state/settings.json\",\"size\":2,\"sha256\":\"bad\"}]}")
	if _, err := ParseBackup(backupReviewZIP(t, a, map[string][]byte{"state/settings.json": []byte("{}")})); err == nil {
		t.Fatal("v2 missing membership entry accepted")
	}
	a = []byte(fmt.Sprintf("{\"format\":\"zm-backup\",\"ver\":2,\"files\":1,\"entries\":[{\"path\":\"state/settings.json\",\"size\":%d,\"sha256\":\"%s\"}]}", 2, strings.Repeat("0", 64)))
	if _, err := ParseBackup(backupReviewZIP(t, a, map[string][]byte{"state/settings.json": []byte("{}")})); err == nil {
		t.Fatal("tampered digest accepted")
	}
}
func TestBackupY03UnifiedWriterAndReaderLimits(t *testing.T) {
	t.Run("per-file", func(t *testing.T) {
		backupReviewFixture(t)
		if err := WriteFileAtomic(P("state", "too-large.bin"), bytes.Repeat([]byte{7}, maxBackupFile+1)); err != nil {
			t.Fatal(err)
		}
		if _, err := CreateBackup("oversized", false, ""); err == nil {
			t.Fatal("accepted file > maxBackupFile")
		}
	})
	t.Run("total", func(t *testing.T) {
		backupReviewFixture(t)
		block := bytes.Repeat([]byte{3}, maxBackupFile)
		for i := 0; i < 4; i++ {
			if err := WriteFileAtomic(P("state", fmt.Sprintf("block-%d.bin", i)), block); err != nil {
				t.Fatal(err)
			}
		}
		if err := WriteFileAtomic(P("state", "overflow.bin"), []byte("x")); err != nil {
			t.Fatal(err)
		}
		if _, err := CreateBackup("overflow", false, ""); err == nil {
			t.Fatal("accepted total > maxBackupTotal")
		}
	})
	t.Run("file-count", func(t *testing.T) {
		backupReviewFixture(t)
		for i := 0; i < maxBackupFiles; i++ {
			if err := WriteFileAtomic(P("state", fmt.Sprintf("f-%04d", i)), []byte{}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := CreateBackup("count", false, ""); err == nil {
			t.Fatal("accepted > maxBackupFiles")
		}
	})
	t.Run("exact-64KiB-manifest", func(t *testing.T) {
		base := []byte("{\"format\":\"zm-backup\",\"ver\":1,\"files\":1}")
		for _, tc := range []struct {
			n     int
			valid bool
		}{{64 << 10, true}, {(64 << 10) + 1, false}} {
			man := append(bytes.Clone(base), bytes.Repeat([]byte(" "), tc.n-len(base))...)
			_, err := ParseBackup(backupReviewZIP(t, man, map[string][]byte{"state/settings.json": []byte("{}")}))
			if (err == nil) != tc.valid {
				t.Fatalf("manifest bytes=%d valid=%v error=%v", tc.n, tc.valid, err)
			}
		}
	})
	t.Run("post-write-corruption-keeps-old-auto-backups", func(t *testing.T) {
		backupReviewFixture(t)
		if err := AutoBackup("first"); err != nil {
			t.Fatal(err)
		}
		before := ListBackups()
		writeCreatedBackup = func(p string, b []byte) error { return WriteFileAtomic(p, []byte("corrupted")) }
		if err := AutoBackup("second"); err == nil {
			t.Fatal("reported success for corrupt on-disk copy")
		}
		after := ListBackups()
		if len(after) != len(before) || after[0].File != before[0].File {
			t.Fatalf("old verified backups pruned: before=%v after=%v", before, after)
		}
	})
}
func TestBackupY06RejectActualSymlinkDestination(t *testing.T) {
	backupReviewFixture(t)
	outside := t.TempDir()
	link := P("state", "alias")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable on this host: %v", err)
	}
	target := filepath.Join(link, "not-here.txt")
	if err := ApplyFileChanges([]FileChange{{Path: target, Data: []byte("unsafe")}}, FileOps{}, nil, nil); err == nil {
		t.Fatal("symlink destination accepted")
	}
	if _, err := os.Stat(filepath.Join(outside, "not-here.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("outside path touched: %v", err)
	}
}
func TestBackupY06RejectWindowsJunction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only junction test")
	}
	backupReviewFixture(t)
	outside := t.TempDir()
	link := P("state", "junction")
	out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", link, outside).CombinedOutput()
	if err != nil {
		t.Skipf("junction creation not permitted: %v %s", err, out)
	}
	defer os.Remove(link)
	if err := GuardAppearancePath(filepath.Join(link, "x.txt")); err == nil {
		t.Fatal("junction not rejected by Windows destination guard")
	}
}
