package doh

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestStatusRejectsPartialState(t *testing.T) {
	isolatedStatusConfig(t)
	dir := app.P("state")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "doh.json")
	raw := `{"provider":"https://192.0.2.1/dns-query","custom_url":"private-fixture","bootstrap":"127.0.0.1","enabled":"wrong"}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	st := Status(false)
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
	if response.Error == "" || strings.Contains(string(b), "private-fixture") || st.Enabled || st.BootCheck.Need {
		t.Fatal("damaged state was accepted or partially exposed")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != raw {
		t.Fatal("status changed damaged state")
	}
}
