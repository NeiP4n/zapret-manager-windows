package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Package 1.3.7 (hunt, H1): the «Неверный токен» dead end. A clean
// self-update never rotates the token — Token() is unchanged since
// 1.2.0 and the update swaps only the exe. The page came from Token()
// being called by a process that cannot READ the token file (the
// state ACL lets only Administrators + SYSTEM in): it fabricated a
// random, unpersisted token, and the panel rightly rejected it. The
// fixes: StoredToken/PanelURL for unelevated callers, and a valid
// cookie winning over a wrong t in /login.

func TestStoredTokenAndPanelURL(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет токен в app.Base")
	}
	app.EnsureDirs()
	tok := "0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := app.WriteText(tokenPath(), tok); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(tokenPath()) })

	got, ok := StoredToken()
	if !ok || got != tok {
		t.Fatalf("StoredToken = %q, %v — want the persisted token", got, ok)
	}
	if url := PanelURL(); url != BaseURL()+"/login?t="+tok {
		t.Fatalf("PanelURL = %q — want the login URL with the stored token", url)
	}

	_ = os.Remove(tokenPath())
	if _, ok := StoredToken(); ok {
		t.Fatal("StoredToken ok без файла токена")
	}
	if url := PanelURL(); url != BaseURL()+"/" {
		t.Fatalf("PanelURL = %q — want the bare panel address", url)
	}
}

func TestLoginWrongToken(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет токен в app.Base")
	}
	app.EnsureDirs()
	tok := Token() // creates the persisted token under ZM_BASE
	h := Handler()
	host := strings.TrimPrefix(BaseURL(), "http://") // the guard rejects foreign hosts

	// No cookie + wrong t: the honest 403 stays.
	bare := httptest.NewRequest(http.MethodGet, "/login?t=wrong", nil)
	bare.Host = host
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, bare)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("без cookie: код %d, want 403", rec.Code)
	}

	// Valid cookie + wrong t: the cookie wins, the user lands on the
	// panel instead of the dead end.
	req := httptest.NewRequest(http.MethodGet, "/login?t=wrong", nil)
	req.Host = host
	req.AddCookie(&http.Cookie{Name: "zm_token", Value: tok})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Fatalf("с cookie: код %d, Location %q — want 302 на /", rec.Code, rec.Header().Get("Location"))
	}
}
