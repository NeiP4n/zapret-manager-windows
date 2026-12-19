package awg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteConfAtomicReplaces(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.conf")
	if err := writeConfAtomic(p, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := writeConfAtomic(p, []byte("new-secret")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "new-secret" {
		t.Fatalf("content %q err %v", b, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}
