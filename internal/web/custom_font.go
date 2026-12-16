package web

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"github.com/zapretmanager/zmwin/internal/app"
	"net/http"
	"os"
	"regexp"
	"strings"
)

var fontIDPattern = regexp.MustCompile("^[0-9a-f]{64}\\.(ttf|otf|woff|woff2)$")

func registerCustomFont() {
	reg("ui_font_set", func(ctx context.Context, a Args) (any, error) {
		raw := a.S("data")
		if len(raw) > 5600000 {
			return nil, fmt.Errorf("шрифт больше 4 МБ")
		}
		if i := strings.IndexByte(raw, ','); i >= 0 {
			raw = raw[i+1:]
		}
		b, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(b) < 12 || len(b) > 4<<20 {
			return nil, fmt.Errorf("неверный файл шрифта")
		}
		ext := ""
		switch string(b[:4]) {
		case "\x00\x01\x00\x00":
			ext = "ttf"
		case "OTTO":
			ext = "otf"
		case "wOFF":
			ext = "woff"
		case "wOF2":
			ext = "woff2"
		}
		if ext == "" {
			return nil, fmt.Errorf("поддерживаются TTF, OTF, WOFF и WOFF2")
		}
		id := fmt.Sprintf("%x.%s", sha256.Sum256(b), ext)
		if err := app.WriteAppearanceFile(app.P("state", "appearance", "fonts", id), b); err != nil {
			return nil, err
		}
		return M{"id": id}, nil
	})
}
func serveCustomFont(w http.ResponseWriter, r *http.Request) {
	if !authed(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/appearance-font/")
	if !fontIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	path := app.P("state", "appearance", "fonts", id)
	b, err := os.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(b)
}
