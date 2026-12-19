package web

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

var startupImageExtensions = []string{"png", "jpg", "gif", "webp"}

func startupImagePath(ext string) string {
	return app.P("state", "appearance", "startup."+ext)
}

// The current startup wallpaper lives in panel state; newer style presets may snapshot it.
func startupImageExtension() string {
	for _, ext := range startupImageExtensions {
		if info, err := os.Stat(startupImagePath(ext)); err == nil && info.Mode().IsRegular() {
			return ext
		}
	}
	return ""
}

func currentStartupImageExtension() string {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	return startupImageExtension()
}

func setStartupImage(data, expected string) error {
	var image []byte
	ext := ""
	if data != "" {
		header, encoded, ok := strings.Cut(data, ",")
		if !ok || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") || len(header) > 100 || len(encoded) > 7<<20 {
			return fmt.Errorf("неверный файл обоев")
		}
		var err error
		image, err = base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(image) == 0 || len(image) > 5<<20 {
			return fmt.Errorf("обои должны быть не больше 5 МБ")
		}
		ext = appearanceMediaExt(image)
		if !startupImageType(ext) {
			return fmt.Errorf("поддерживаются PNG, JPEG, GIF и WebP")
		}
	}
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return err
	}
	var changes []app.FileChange
	for _, candidate := range startupImageExtensions {
		path := filepath.Clean(startupImagePath(candidate))
		if candidate == ext {
			changes = append(changes, app.FileChange{Path: path, Data: image})
		} else {
			changes = append(changes, app.FileChange{Path: path, Remove: true})
		}
	}
	settings := app.S()
	return commitAppearancePalette(changes, "", settings.Theme, &settings.ThemePalette, nil)
}

func startupImageType(ext string) bool {
	for _, allowed := range startupImageExtensions {
		if ext == allowed {
			return true
		}
	}
	return false
}

func serveStartupImage(w http.ResponseWriter, r *http.Request) {
	ext := startupImageExtension()
	if ext == "" {
		http.NotFound(w, r)
		return
	}
	mime := map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif", "webp": "image/webp"}
	w.Header().Set("Content-Type", mime[ext])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, startupImagePath(ext))
}
