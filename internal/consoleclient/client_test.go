package consoleclient

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestFixedQueryProtocol(t *testing.T) {
	var prev string
	for i := 0; i < 2; i++ {
		var out bytes.Buffer
		c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			data, _ := io.ReadAll(r.Body)
			nonce := r.Header.Get("X-ZM-Console-Nonce")
			if r.Method != "POST" || r.URL.Path != "/api/console_access_query" || r.Header.Get("X-ZM") != "1" || string(data) != `{"command":"jobs"}` || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || nonce == prev || !VerifyRequestProof("fixture-token", nonce, "jobs", r.Header.Get("X-ZM-Console-Proof")) {
				t.Fatal("request contract mismatch")
			}
			prev = nonce
			reply := `{"schema_version":1,"running_jobs":0}`
			h := http.Header{}
			h.Set("X-ZM-Console-Proof", ResponseProof("fixture-token", nonce, []byte(reply)))
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply)), Header: h}, nil
		})}
		if err := Query(context.Background(), c, "http://127.0.0.1:17580", "fixture-token", "jobs", &out); err != nil || !strings.Contains(out.String(), `"running_jobs":0`) {
			t.Fatalf("out=%q err=%v", &out, err)
		}
	}
}
func TestRejectsUnverifiedSuccessAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		code       int
	}{{"missing", "", 200}, {"tampered", "bad", 200}, {"wrong nonce", "replay", 200}, {"forged-error", "", 400}} {
		t.Run(tc.name, func(t *testing.T) {
			c := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				nonce := r.Header.Get("X-ZM-Console-Nonce")
				h := http.Header{}
				reply := `{"error":"untrusted local listener"}`
				switch tc.mode {
				case "bad":
					h.Set("X-ZM-Console-Proof", ResponseProof("fixture-token", nonce, []byte("different body")))
				case "replay":
					h.Set("X-ZM-Console-Proof", ResponseProof("fixture-token", "00000000000000000000000000000000", []byte(reply)))
				}
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(reply)), Header: h}, nil
			})}
			var out bytes.Buffer
			err := Query(context.Background(), c, "http://127.0.0.1:17580", "fixture-token", "jobs", &out)
			if err == nil || !strings.Contains(err.Error(), "не подтверждён") || strings.Contains(err.Error(), "untrusted") || out.Len() != 0 {
				t.Fatalf("unexpected result: %v / %q", err, &out)
			}
		})
	}
}
