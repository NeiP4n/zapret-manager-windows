package app

import (
	"os"
	"testing"
)

// Package 1.3.4: the shared version comparison and the installed-version
// record behind the launcher's downgrade gate.

func TestNewerVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.10.0", "1.9.3", true},  // numeric, not lexicographic
		{"1.9.3", "1.10.0", false}, //
		{"v1.10.0", "1.9.3", true}, // v-prefix on the left
		{"1.9.3", "v1.10.0", false},
		{"v1.3.4", "v1.3.4", false}, // equal
		{"1.3", "1.3.1", false},     // shorter is older when the rest is non-zero
		{"1.3.1", "1.3", true},
		{"2.0", "1.99.99", true},
		{"1.0.0", "1.0.0", false},
		{"abc", "1.0.0", false}, // garbage parses as 0
		{"1.0.0", "abc", true},
		// prerelease: beta is newer than the previous release, but older than the final one
		{"1.4.0-beta.1", "1.3.24", true},
		{"1.3.24", "1.4.0-beta.1", false},
		{"1.4.0", "1.4.0-beta.1", true},
		{"1.4.0-beta.1", "1.4.0", false},
		{"1.4.0-beta.2", "1.4.0-beta.1", true},
		{"1.4.0-beta.10", "1.4.0-beta.2", true},
		{"1.4.0-beta.1", "1.4.0-beta", true},
		{"1.4.0-rc.1", "1.4.0-beta.2", true},
		{"v1.4.0-beta.1", "v1.4.0-beta.1", false},
		{"1.4.0-beta.1", "1.4.0-beta.1", false},
	}
	for _, c := range cases {
		if got := NewerVersion(c.a, c.b); got != c.want {
			t.Errorf("NewerVersion(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestReadInstalledVersion(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет в app.Base")
	}
	EnsureDirs()
	p := installedVersionPath()
	_ = os.Remove(p)
	t.Cleanup(func() { _ = os.Remove(p) })

	// absent file
	if v, ok := ReadInstalledVersion(); ok || v != "" {
		t.Fatalf("нет файла: ReadInstalledVersion = %q, %v — want \"\", false", v, ok)
	}
	// corrupt JSON
	if err := os.WriteFile(p, []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, ok := ReadInstalledVersion(); ok || v != "" {
		t.Fatalf("битый JSON: ReadInstalledVersion = %q, %v — want \"\", false", v, ok)
	}
	// empty version
	if err := os.WriteFile(p, []byte(`{"version":"","ts":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, ok := ReadInstalledVersion(); ok || v != "" {
		t.Fatalf("пустая версия: ReadInstalledVersion = %q, %v — want \"\", false", v, ok)
	}
	// valid record written by the service-side note
	old := Version
	Version = "9.9.9"
	t.Cleanup(func() { Version = old })
	NoteInstalledVersion()
	if v, ok := ReadInstalledVersion(); !ok || v != "9.9.9" {
		t.Fatalf("валидная запись: ReadInstalledVersion = %q, %v — want \"9.9.9\", true", v, ok)
	}
}
