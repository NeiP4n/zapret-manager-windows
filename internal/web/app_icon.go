package web

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

var applyAppIcon = osx.SetAppIcon

func registerAppIcon() {
	reg("app_icon_get", func(ctx context.Context, a Args) (any, error) {
		return M{"app_icon": app.S().AppIcon}, nil
	})
	reg("app_icon_set", func(ctx context.Context, a Args) (any, error) {
		id := a.S("id")
		if !app.ValidAppIcon(id) {
			return nil, fmt.Errorf("неизвестный значок приложения")
		}
		return job("app_icon", "Изменение значка приложения", func(j *app.Job) error {
			j.Say("==> Обновляем значок приложения и ярлыков")
			return applyAppIcon(id)
		})
	})
}

// Only immutable built-in resources; user input never selects a filesystem path.
func serveAppIcon(w http.ResponseWriter, r *http.Request) {
	if !authed(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, ok := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/app-icon/"), ".ico")
	data, exists := app.AppIconBytes(id)
	if !ok || !exists {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/x-icon")
	w.Header().Set("Cache-Control", "private, no-cache")
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
}
