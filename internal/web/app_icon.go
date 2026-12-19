package web

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

var applyAppIcon = osx.SetAppIcon

func registerAppIcon() {
	reg("app_icon_get", func(ctx context.Context, a Args) (any, error) {
		id := app.S().AppIcon
		return M{"app_icon": id, "design": app.ReadIconDesign(id)}, nil
	})
	reg("app_icon_set", func(ctx context.Context, a Args) (any, error) {
		id := a.S("id")
		if !app.ValidAppIcon(id) {
			return nil, fmt.Errorf("неизвестный значок приложения")
		}
		return job(ctx, "app_icon", "Изменение значка приложения", func(j *app.Job) error {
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
	name := strings.TrimPrefix(r.URL.Path, "/app-icon/")
	if id, pngRequest := strings.CutSuffix(name, ".png"); pngRequest {
		var data []byte
		if id == app.DefaultAppIcon {
			size := 64
			if r.URL.Query().Get("size") == "256" {
				size = 256
			}
			data, _ = app.ClassicIconPNG(r.URL.Query().Get("accent"), size)
		} else if ico, ok := app.AppIconBytes(id); ok {
			data = iconPNGFrame(ico)
		}
		if len(data) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, no-cache")
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
		return
	}
	id, ok := strings.CutSuffix(name, ".ico")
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

// Select the largest embedded PNG frame. All shipped and generated icons
// include PNG frames, which browsers can display consistently at tab sizes.
func iconPNGFrame(ico []byte) []byte {
	if len(ico) < 6 || binary.LittleEndian.Uint16(ico[2:4]) != 1 {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(ico[4:6]))
	if n > (len(ico)-6)/16 {
		return nil
	}
	var best []byte
	bestSize := 0
	for i := 0; i < n; i++ {
		e := ico[6+i*16 : 6+(i+1)*16]
		size := int(e[0])
		if size == 0 {
			size = 256
		}
		length, offset := uint64(binary.LittleEndian.Uint32(e[8:12])), uint64(binary.LittleEndian.Uint32(e[12:16]))
		if size <= bestSize || offset+length > uint64(len(ico)) || length < 8 {
			continue
		}
		frame := ico[offset : offset+length]
		if string(frame[:8]) != "\x89PNG\r\n\x1a\n" {
			continue
		}
		best, bestSize = frame, size
	}
	return best
}
