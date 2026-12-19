package web

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStartupWallpaperPersistsAndAppearsInInitialHTML(t *testing.T) {
	appearanceFixture(t)
	image := fixtureArt(t, ".png", 1)
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	if err := setStartupImage(data, ""); err != nil {
		t.Fatal(err)
	}
	if got := currentStartupImageExtension(); got != "png" {
		t.Fatalf("extension: %q", got)
	}
	w := httptest.NewRecorder()
	serveIndex(w)
	if !strings.Contains(w.Body.String(), `src="/startup-background"`) {
		t.Fatal("wallpaper missing from initial HTML")
	}
	w = httptest.NewRecorder()
	serveStartupImage(w, httptest.NewRequest("GET", "/startup-background", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || string(w.Body.Bytes()) != string(image) {
		t.Fatal("wallpaper response differs from uploaded image")
	}
	if err := setStartupImage("data:image/png;base64,bm90LWFuLWltYWdl", ""); err == nil {
		t.Fatal("accepted invalid image")
	}
	if currentStartupImageExtension() != "png" {
		t.Fatal("invalid upload replaced wallpaper")
	}
	if err := setStartupImage("", ""); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	serveIndex(w)
	if strings.Contains(w.Body.String(), `src="/startup-background"`) {
		t.Fatal("removed wallpaper remains in HTML")
	}
}
