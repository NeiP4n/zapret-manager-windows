package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKVLoadChecked(t *testing.T) {
	dir := t.TempDir()
	k := &KV{path: filepath.Join(dir, "fixture.json")}
	defaults := struct{ Value int }{Value: 42}
	v := defaults
	if err := k.LoadChecked(&v); err != nil || v != defaults {
		t.Fatalf("missing file: %+v, %v", v, err)
	}
	for _, raw := range []string{"", "null", "  null\n", "{", `{"Value":"wrong"}`} {
		if err := os.WriteFile(k.path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := k.LoadChecked(&v); err == nil {
			t.Fatal("corrupt file accepted")
		}
	}
	if err := k.Save(map[string]int{"Value": 17}); err != nil {
		t.Fatal(err)
	}
	if err := k.LoadChecked(&v); err != nil || v.Value != 17 {
		t.Fatalf("valid: %+v, %v", v, err)
	}
	if err := (&KV{path: dir}).LoadChecked(&v); err == nil {
		t.Fatal("unreadable directory accepted")
	}
}
