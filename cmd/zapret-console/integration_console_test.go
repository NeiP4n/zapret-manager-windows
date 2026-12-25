package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/consoleclient"
)

// Exercise the real read-only CLI command dispatcher and HMAC client against
// a synthetic loopback service. No real Manager key, UAC, PATH or install.
func TestIntegrationConsoleReadOnlyProof(t *testing.T) {
	const token = "fixture-token-for-integration-only"
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, e := io.ReadAll(r.Body)
		if e != nil {
			t.Error(e)
			return
		}
		command := strings.TrimSuffix(strings.TrimPrefix(string(payload), `{"command":"`), `"}`)
		nonce := r.Header.Get("X-ZM-Console-Nonce")
		if r.Method != http.MethodPost || r.URL.Path != "/api/console_access_query" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || !consoleclient.VerifyRequestProof(token, nonce, command, r.Header.Get("X-ZM-Console-Proof")) {
			t.Error("invalid query proof or unexpected request")
			http.Error(w, "denied", 401)
			return
		}
		seen = append(seen, command)
		reply := []byte(fmt.Sprintf(`{"schema_version":1,"fixture_command":%q}`, command))
		w.Header().Set("X-ZM-Console-Proof", consoleclient.ResponseProof(token, nonce, reply))
		w.Write(reply)
	}))
	defer srv.Close()
	query := func(command string, w io.Writer) error {
		return consoleclient.Query(context.Background(), srv.Client(), srv.URL, token, command, w)
	}
	for _, command := range []string{"status", "components", "jobs"} {
		var out, errOut bytes.Buffer
		if code := run([]string{command, "--json"}, &out, &errOut, func() bool { return true }, query); code != 0 || !strings.Contains(out.String(), command) {
			t.Fatalf("%s exit=%d stdout=%s stderr=%s", command, code, &out, &errOut)
		}
	}
	if len(seen) != 3 {
		t.Fatal(seen)
	}
	for _, command := range []string{"install", "status --enable"} {
		var out, errOut bytes.Buffer
		if run(strings.Fields(command), &out, &errOut, func() bool { return true }, query) != 2 {
			t.Fatalf("mutating command accepted: %s", command)
		}
	}
	var out, errOut bytes.Buffer
	if run([]string{"jobs"}, &out, &errOut, func() bool { return false }, query) != 1 || len(seen) != 3 {
		t.Fatal("unelevated read or mutating action reached API")
	}
}
