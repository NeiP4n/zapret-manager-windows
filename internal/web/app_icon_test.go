package web

import (
	"bytes"
	"image/png"
	"io"
	"net/http"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestAppIconAPIWithMock(t *testing.T) {
	oldSettings := app.S()
	srv, tok := setupPanel(t)
	original := applyAppIcon
	applyAppIcon = app.SetAppIconChecked // never touch a Windows shortcut
	t.Cleanup(func() { applyAppIcon = original; app.Update(func(s *app.Settings) { *s = oldSettings }) })
	_, bad := post(t, srv, tok, "app_icon_set", `{"id":"../evil"}`, true)
	if bad["error"] == nil {
		t.Fatal("invalid ID accepted")
	}
	_, started := post(t, srv, tok, "app_icon_set", `{"id":"blue"}`, true)
	if started["job"] != "app_icon" {
		t.Fatalf("unexpected job: %v", started)
	}
	waitJob(t, srv, tok, "app_icon")
	_, saved := post(t, srv, tok, "app_icon_get", `{}`, true)
	if saved["app_icon"] != "blue" {
		t.Fatalf("not persisted: %v", saved)
	}
	for _, tc := range []struct {
		path string
		auth bool
		code int
	}{
		{"/app-icon/blue.ico", true, 200}, {"/app-icon/graphite.ico", false, 403}, {"/app-icon/invalid.ico", true, 404},
	} {
		req, err := http.NewRequest(http.MethodGet, srv.URL+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.auth {
			req.AddCookie(&http.Cookie{Name: "zm_token", Value: tok})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != tc.code {
			t.Fatalf("%s: HTTP %d want %d", tc.path, resp.StatusCode, tc.code)
		}
		if tc.code == 200 {
			want, _ := app.AppIconBytes("blue")
			if !bytes.Equal(body, want) {
				t.Fatal("served asset differs from tray asset")
			}
		}
	}
}

func TestBrowserIconPNG(t *testing.T) {
	srv, tok := setupPanel(t)
	for _, path := range []string{"/app-icon/classic.png?accent=%2312ab34", "/app-icon/blue.png", "/app-icon/graphite.png"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.AddCookie(&http.Cookie{Name: "zm_token", Value: tok})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, err = png.Decode(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || err != nil {
			t.Fatalf("%s: status=%d type=%s decode=%v", path, resp.StatusCode, resp.Header.Get("Content-Type"), err)
		}
	}
}
