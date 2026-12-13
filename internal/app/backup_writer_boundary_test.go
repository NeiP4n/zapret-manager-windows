package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Y03 writer boundary: the *creation* path must accept exactly 64 KiB,
// not only the parser; an extra byte must fail without deleting old copies.
func TestBackupY03WriterExactly64KiBManifest(t *testing.T) {
	backupReviewFixture(t)
	files, err := scopedFilesChecked()
	if err != nil {
		t.Fatal(err)
	}
	name := "writer-boundary"
	man := backupManifest{Format: backupFormat, Ver: 2, App: Version, Created: time.Now().Unix(), Name: name, Auto: false, Reason: "x", Files: len(files)}
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(Base, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		man.Entries = append(man.Entries, backupEntry{Path: rel, Size: int64(len(b)), SHA256: shaOf(b)})
	}
	baseline, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	padding := maxBackupManifest - len(baseline)
	if padding < 0 {
		t.Fatalf("metadata already exceeds manifest budget by %d", -padding)
	}
	reason := strings.Repeat("x", padding+1)
	info, err := CreateBackup(name, false, reason)
	if err != nil {
		t.Fatalf("writer rejected exactly 64 KiB manifest: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(backupsDir(), info.File))
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var manifest []byte
	for _, f := range zr.File {
		if f.Name != "manifest.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		manifest, err = io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(manifest) != maxBackupManifest {
		t.Fatalf("writer created %d bytes, want %d", len(manifest), maxBackupManifest)
	}
	bk, err := ParseBackup(raw)
	if err != nil || !bk.Complete() {
		t.Fatalf("generated boundary archive invalid: %v", err)
	}
	before := len(ListBackups())
	if _, err := CreateBackup(name, false, reason+"x"); err == nil {
		t.Fatal("writer accepted 64 KiB + 1 byte manifest")
	}
	if after := len(ListBackups()); after != before {
		t.Fatalf("failed writer changed backups: before=%d after=%d", before, after)
	}
}
