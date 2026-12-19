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
	"os"
	"strconv"
	"strings"
)

func registerCustomIcon() {
	registerIconDraftSlots()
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

func iconDraftPath(slot int) string {
	return app.P("icons", fmt.Sprintf("draft-slot-%d.json", slot))
}

func registerIconDraftSlots() {
	reg("app_icon_slot_list", func(_ context.Context, _ Args) (any, error) {
		app.AppearanceMu.Lock()
		defer app.AppearanceMu.Unlock()
		var slots [3]*app.IconDesign
		for i := range slots {
			data, err := os.ReadFile(iconDraftPath(i + 1))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("не удалось прочитать слот %d", i+1)
			}
			var design app.IconDesign
			if len(data) <= 2048 && json.Unmarshal(data, &design) == nil && design.Valid() {
				slots[i] = &design
			}
		}
		return map[string]any{"slots": slots}, nil
	})
	reg("app_icon_slot_save", func(_ context.Context, a Args) (any, error) {
		slot, err := strconv.Atoi(a.S("slot"))
		if err != nil || slot < 1 || slot > 3 {
			return nil, fmt.Errorf("укажите слот от 1 до 3")
		}
		raw := a.S("design")
		var design app.IconDesign
		if len(raw) > 2048 || json.Unmarshal([]byte(raw), &design) != nil || !design.Valid() {
			return nil, fmt.Errorf("некорректный дизайн значка")
		}
		data, err := json.Marshal(design)
		if err != nil {
			return nil, err
		}
		app.AppearanceMu.Lock()
		defer app.AppearanceMu.Unlock()
		if err := app.WriteAppearanceFile(iconDraftPath(slot), data); err != nil {
			return nil, fmt.Errorf("не удалось сохранить слот %d", slot)
		}
		return map[string]any{"ok": true}, nil
	})
}
