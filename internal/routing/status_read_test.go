package routing

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestStatusRejectsPartialState(t *testing.T) {
	base, old := app.Base, kv
	app.Base = t.TempDir()
	kv = app.NewKV("routing")
	t.Cleanup(func() { app.Base = base; kv = old })
	dir := app.P("state")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "routing.json")
	raw := `{"controller_port":"wrong","secret":"private-fixture","mode":"private-fixture"}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	st := Status()
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(b, &response); err != nil {
		t.Fatal(err)
	}
	if response.Error == "" || strings.Contains(string(b), "private-fixture") || st.Ready || st.UIURL != "" || st.Config.CtrlPort != 9097 {
		t.Fatal("damaged state was accepted or partially exposed")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != raw {
		t.Fatal("status changed damaged state")
	}
}
