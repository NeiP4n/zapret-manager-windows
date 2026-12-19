package web

import (
	"context"
	"github.com/zapretmanager/zmwin/internal/consoleclient"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestConsoleAccessGate(t *testing.T) {
	old := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	defer func() { app.Base = old; app.ReloadSettings() }()
	if err := os.MkdirAll(app.P("state"), 0700); err != nil {
		t.Fatal(err)
	}
	registerAll()
	ctx := context.Background()
	get, set, query := routes["console_access_get"], routes["console_access_set"], routes["console_access_query"]
	if get == nil || set == nil || query == nil {
		t.Fatal("console access routes are not registered")
	}
	out, err := get(ctx, nil)
	if err != nil || out.(M)["enabled"] != false {
		t.Fatalf("default must be disabled: %v %v", out, err)
	}
	if _, err = query(ctx, Args{"command": "status"}); err == nil {
		t.Fatal("disabled status accepted")
	}
	if _, err = set(ctx, Args{"enabled": "true"}); err == nil {
		t.Fatal("string accepted instead of boolean")
	}
	if _, err = set(ctx, Args{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	app.ReloadSettings()
	out, err = get(ctx, nil)
	if err != nil || out.(M)["enabled"] != true {
		t.Fatalf("enable was not persisted: %v %v", out, err)
	}
	for _, cmd := range []string{"status", "components", "jobs"} {
		v, e := query(ctx, Args{"command": cmd})
		if e != nil || v == nil {
			t.Fatalf("%s: %v %v", cmd, v, e)
		}
	}
	for _, cmd := range []string{"vpn_pick", "install", "console_access_set", "../status", "status "} {
		if _, err = query(ctx, Args{"command": cmd}); err == nil {
			t.Fatalf("unsupported command allowed: %s", cmd)
		}
	}
	if _, err = set(ctx, Args{"enabled": false}); err != nil {
		t.Fatal(err)
	}
	if _, err = query(ctx, Args{"command": "components"}); err == nil {
		t.Fatal("disabled components accepted")
	}
}

func TestConsoleAccessMutualProof(t *testing.T) {
	old := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	defer func() { app.Base = old; app.ReloadSettings() }()
	if err := os.MkdirAll(app.P("state"), 0700); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("x", 40)
	if err := os.WriteFile(app.P("state", "token"), []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	nonce := "4e4e4e4e4e4e4e4e4e4e4e4e4e4e4e4e"
	handler := Handler()
	do := func(body, proof, requestNonce string, cookie bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", BaseURL()+"/api/console_access_query", strings.NewReader(body))
		req.Header.Set("X-ZM", "1")
		req.Header.Set("X-ZM-Console-Nonce", requestNonce)
		req.Header.Set("X-ZM-Console-Proof", proof)
		if cookie {
			req.AddCookie(&http.Cookie{Name: "zm_token", Value: token})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	proof := consoleclient.RequestProof(token, nonce, "status")
	if rec := do("{\"command\":\"status\"}", "", nonce, true); rec.Code != http.StatusUnauthorized {
		t.Fatal("web cookie alone authenticated the CLI")
	}
	if rec := do("{\"command\":\"components\"}", proof, nonce, false); rec.Code != http.StatusUnauthorized {
		t.Fatal("proof was not bound to command")
	}
	if rec := do("{\"command\":\"status\"}", proof, "bad_nonce", false); rec.Code != http.StatusUnauthorized {
		t.Fatal("invalid nonce accepted")
	}
	rec := do("{\"command\":\"status\"}", proof, nonce, false)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "выключен") ||
		!consoleclient.VerifyResponseProof(token, nonce, rec.Body.Bytes(), rec.Header().Get("X-ZM-Console-Proof")) {
		t.Fatal("disabled result not proven by service")
	}
	if _, err := app.UpdateChecked(func(s *app.Settings) { s.ConsoleAccess = true }); err != nil {
		t.Fatal(err)
	}
	rec = do("{\"command\":\"status\"}", proof, nonce, false)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "schema_version") || !consoleclient.VerifyResponseProof(token, nonce, rec.Body.Bytes(), rec.Header().Get("X-ZM-Console-Proof")) {
		t.Fatal("status result not proven by service")
	}
	if strings.Contains(rec.Body.String(), token) {
		t.Fatal("token escaped into response")
	}
}
