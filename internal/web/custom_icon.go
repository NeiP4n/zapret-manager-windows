package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/zapretmanager/zmwin/internal/app"
	"image/png"
	"strings"
)

func registerCustomIcon() {
	reg("app_icon_custom_set", func(ctx context.Context, a Args) (any, error) {
		raw := strings.TrimPrefix(a.S("png"), "data:image/png;base64,")
		if len(raw) > 1500000 {
			return nil, fmt.Errorf("значок слишком большой")
		}
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("неверный PNG")
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != 256 || cfg.Height != 256 {
			return nil, fmt.Errorf("ожидается PNG 256 × 256")
		}
		if _, err = png.Decode(bytes.NewReader(data)); err != nil {
			return nil, fmt.Errorf("повреждённый PNG")
		}
		sum := sha256.Sum256(data)
		id := fmt.Sprintf("custom-%x", sum[:8])
		var design *app.IconDesign
		if rawDesign := a.S("design"); rawDesign != "" {
			design = new(app.IconDesign)
			if len(rawDesign) > 2048 || json.Unmarshal([]byte(rawDesign), design) != nil || !design.Valid() {
				return nil, fmt.Errorf("некорректный дизайн значка")
			}
		}
		ico, err := app.CustomIconICO(data)
		if err != nil {
			return nil, err
		}
		if err := app.WriteAppearanceFile(app.P("icons", id+".ico"), ico); err != nil {
			return nil, err
		}
		if design != nil {
			if err := app.SaveIconDesign(id, *design); err != nil {
				return nil, err
			}
		}
		return job(ctx, "app_icon", "Изменение значка приложения", func(j *app.Job) error { return applyAppIcon(id) })
	})
}
