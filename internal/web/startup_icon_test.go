package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestInitialHTMLUsesSavedIconBeforeJavaScript(t *testing.T) {
	appearanceFixture(t)
	for _, item := range []struct{ id, url string }{
		{"blue", "/app-icon/blue.png"},
		{"graphite", "/app-icon/graphite.png"},
		{"custom-0123456789abcdef", "/app-icon/custom-0123456789abcdef.png"},
		{"classic", "/app-icon/classic.png?accent=%23e99b80"},
	} {
		t.Run(item.id, func(t *testing.T) {
			app.Update(func(s *app.Settings) { s.AppIcon = item.id })
			w := httptest.NewRecorder()
			serveIndex(w)
			html := w.Body.String()
			for _, expected := range []string{
				"data-app-icon=\"" + item.id + "\"",
				"id=\"startup-icon\" src=\"" + item.url + "\"",
				"id=\"appFavicon\" rel=\"icon\" href=\"" + item.url + "\" data-fallback=\"data:image/svg+xml,",
			} {
				if !strings.Contains(html, expected) {
					t.Errorf("initial markup is missing %q", expected)
				}
			}
		})
	}
}
