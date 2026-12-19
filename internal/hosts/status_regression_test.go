package hosts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestStatusDistinguishesHostsFileStates(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wantState string
		wantLines int
		text      string
	}{
		{name: "missing", wantState: "missing"},
		{name: "empty", wantState: "ok"},
		{name: "unterminated", wantState: "ok", wantLines: 1, text: "127.0.0.1 localhost"},
		{name: "populated", wantState: "ok", wantLines: 2, text: "# fixture\r\n127.0.0.1 localhost\r\n"},
		{name: "unreadable_directory", wantState: "unreadable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			t.Setenv("ZM_BASE", base)
			previous := app.Base
			app.Base = base
			t.Cleanup(func() { app.Base = previous })
			path := filepath.Join(base, "dev-hosts")
			if got := Path(); got != path {
				t.Fatalf("unsafe fixture path: got %q; want %q", got, path)
			}
			switch tc.name {
			case "empty", "populated", "unterminated":
				if err := os.WriteFile(path, []byte(tc.text), 0600); err != nil {
					t.Fatal(err)
				}
			case "unreadable_directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			got := Status()
			b, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				FileState string `json:"file_state"`
			}
			if err := json.Unmarshal(b, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.FileState != tc.wantState {
				t.Errorf("file_state = %q; want %q", wire.FileState, tc.wantState)
			}
			if got.Size != int64(len(tc.text)) || got.Lines != tc.wantLines {
				t.Errorf("status metadata: size=%d lines=%d; want size=%d lines=%d", got.Size, got.Lines, len(tc.text), tc.wantLines)
			}
			if len(got.Items) != len(Order) {
				t.Errorf("status lost preset catalog: got %d items; want %d", len(got.Items), len(Order))
			}
		})
	}
}
