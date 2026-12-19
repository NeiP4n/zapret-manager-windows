//go:build windows

package osx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestDesktopCLIReceiptOnlyRecognisesOwnedPayload(t *testing.T) {
	dir := `C:\ProgramData\ZapretManager\cli`
	payload := []byte("MZ test fixture")
	want := sha256.Sum256(payload)
	good := consoleReceipt{Owner: consoleReceiptOwner, SHA256: hex.EncodeToString(want[:]), Path: dir}
	raw, _ := json.Marshal(good)
	decoded, err := decodeConsoleReceipt(raw, dir)
	if err != nil || !consoleReceiptMatches(decoded, payload) || consoleReceiptMatches(decoded, []byte("MZ unrelated")) {
		t.Fatalf("invalid ownership result %v", err)
	}
	for _, bad := range []consoleReceipt{{Owner: "someone else", SHA256: good.SHA256}, {Owner: good.Owner, SHA256: "000"}, {Owner: good.Owner, SHA256: good.SHA256, Path: `C:\Other\cli`}} {
		raw, _ := json.Marshal(bad)
		if _, err := decodeConsoleReceipt(raw, dir); err == nil {
			t.Fatalf("accepted unsafe receipt %+v", bad)
		}
	}
	raw, _ = json.Marshal(good)
	if _, err := decodeConsoleReceipt(append(raw, []byte("{}")...), dir); err == nil {
		t.Fatal("accepted trailing receipt")
	}
}
func TestDesktopCLIPathRemovalOnlyOwnsExactLiteral(t *testing.T) {
	dir := `C:\ProgramData\ZapretManager\cli`
	equivalent := `%ProgramData%\ZapretManager\cli`
	differentCase := strings.ToLower(dir)
	quoted := `"` + dir + `"`
	neighbors := []string{`C:\Other\bin`, equivalent, differentCase, quoted, "", `D:\Other\CLI`}
	raw := strings.Join(append(append([]string{}, neighbors[:2]...), append([]string{dir}, neighbors[2:]...)...), ";")
	got, found, err := removeOwnedConsolePathEntry(raw, dir)
	if err != nil || !found || got != strings.Join(neighbors, ";") {
		t.Fatalf("removed unrelated entry: %q, %v, %v", got, found, err)
	}
	if got, found, err = removeOwnedConsolePathEntry(got, dir); err != nil || found || got != strings.Join(neighbors, ";") {
		t.Fatal("not idempotent on absent entry")
	}
	if got, found, err = removeOwnedConsolePathEntry(dir+";"+dir, dir); err == nil || found || got != dir+";"+dir {
		t.Fatal("ambiguous duplicate should be preserved")
	}
}
