package cli

import (
	"bytes"
	"context"
	"github.com/zapretmanager/zmwin/internal/consoleclient"
	"io"
	"net/http"
	"strings"
	"testing"
)

type consoleRoundTrip func(*http.Request) (*http.Response, error)

func (f consoleRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestConsoleQueryContract(t *testing.T) {
	for _, tt := range []struct {
		name, reply string
		code        int
		ok          bool
	}{
		{"status", "{\"schema_version\":1,\"version\":\"test\"}", 200, true},
		{"disabled", "{\"error\":\"disabled\"}", 200, false},
		{"redirect", "{}", 302, false},
		{"unauthorized", "{}", 401, false},
		{"schema mismatch", "{\"schema_version\":2}", 200, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := &http.Client{Transport: consoleRoundTrip(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "127.0.0.1:17777" || req.URL.Path != "/api/console_access_query" || req.URL.RawQuery != "" || req.Method != "POST" {
					t.Fatalf("unscoped request: %s %s", req.Method, req.URL)
				}
				nonce := req.Header.Get("X-ZM-Console-Nonce")
				if req.Header.Get("Cookie") != "" || !consoleclient.VerifyRequestProof("fixture-token", nonce, "status", req.Header.Get("X-ZM-Console-Proof")) {
					t.Fatal("missing local proof or leaked cookie")
				}
				b, _ := io.ReadAll(req.Body)
				if string(b) != "{\"command\":\"status\"}" {
					t.Fatalf("body=%s", b)
				}
				return &http.Response{StatusCode: tt.code, Header: http.Header{"X-Zm-Console-Proof": []string{consoleclient.ResponseProof("fixture-token", nonce, []byte(tt.reply))}}, Body: io.NopCloser(strings.NewReader(tt.reply))}, nil
			})}
			var out bytes.Buffer
			err := queryConsole(context.Background(), client, "http://127.0.0.1:17777", "fixture-token", "status", &out)
			if (err == nil) != tt.ok {
				t.Fatalf("err=%v, stdout=%s", err, out.String())
			}
			if !tt.ok && out.Len() != 0 {
				t.Fatal("error written to stdout")
			}
			if strings.Contains(out.String(), "fixture-token") {
				t.Fatal("credential leaked in stdout")
			}
		})
	}
}
