package awg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestTunnelConfigStatusKeepsBrokenEntries(t *testing.T) {
	previous := app.Base
	app.Base = t.TempDir()
	t.Cleanup(func() { app.Base = previous })
	if err := os.MkdirAll(Dir(), 0700); err != nil {
		t.Fatal(err)
	}
	key := "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	makeValid := func(sep string) string {
		return strings.Join([]string{"[Interface]", "PrivateKey = " + key, "Address = 192.0.2.2/32", "Jc = 4", "", "[Peer]", "PublicKey = " + key, "AllowedIPs = 192.0.2.0/24", "Endpoint = 192.0.2.1:51820"}, sep)
	}
	tests := map[string]string{
		"test-awg-valid":         makeValid("\r\n"),
		"test-awg-junk":          "not a config",
		"test-awg-bad-key":       strings.Replace(makeValid("\n"), key, "private-placeholder-is-not-a-key", 1),
		"test-awg-wrong-section": "[Interface]\nPublicKey = " + key + "\n[Peer]\nPrivateKey = " + key,
		"test-awg-short-peer":    "[Interface]\nPrivateKey = " + key + "\n[Peer]\n",
	}
	for name, cfg := range tests {
		if err := os.WriteFile(filepath.Join(Dir(), name+".conf"), []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
	}
	out := tunnels(func(name string) int64 { t.Fatalf("unexpected handshake: %s", name); return 0 })
	if len(out) != len(tests) {
		t.Fatalf("got %d entries, want %d", len(out), len(tests))
	}
	for _, e := range out {
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		var row struct {
			ConfigError string `json:"config_error"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		if got, want := row.ConfigError != "", e.Name != "test-awg-valid"; got != want {
			t.Errorf("%s config_error=%q, want error %v", e.Name, row.ConfigError, want)
		}
		if strings.Contains(row.ConfigError, "private-placeholder") || strings.Contains(row.ConfigError, key) {
			t.Error("config error contains config contents")
		}
	}
}
