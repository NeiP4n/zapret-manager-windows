package app

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

// Bughunt 1.3.9/3: the containment check must be separator-aware —
// "../mihomo2/evil.txt" shares a bare string prefix with the
// destination "…/mihomo" while pointing at a sibling folder.
func TestInsideDir(t *testing.T) {
	dst := filepath.Join("base", "tools", "mihomo")
	if !insideDir(dst, filepath.Join(dst, "mihomo.exe")) {
		t.Error("a file inside dst must pass")
	}
	if insideDir(dst, filepath.Join("base", "tools", "mihomo2", "evil.exe")) {
		t.Error("a sibling with a shared prefix must NOT pass")
	}
	if insideDir(dst, filepath.Join("base", "tools", "other.exe")) {
		t.Error("a file outside dst must NOT pass")
	}
}

func TestUnzipZipSlip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "a.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../mihomo2/evil.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("evil")); err != nil {
		t.Fatal(err)
	}
	w2, err := zw.Create("ok.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w2.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "mihomo")
	if _, err := Unzip(zipPath, dst, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mihomo2", "evil.txt")); !os.IsNotExist(err) {
		t.Fatal("zip-slip: entry escaped the destination folder")
	}
	if _, err := os.Stat(filepath.Join(dst, "ok.txt")); err != nil {
		t.Fatalf("normal entry missing: %v", err)
	}
}
