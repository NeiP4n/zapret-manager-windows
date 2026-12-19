package web

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"path/filepath"
)

func validateSlotImage(name string, b []byte) error {
	ext := filepath.Ext(name)
	if len(b) == 0 || len(b) > 6<<20 || imgExt[http.DetectContentType(b)] != ext {
		return fmt.Errorf("картинка повреждена или имеет неверный формат: %s", name)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 32<<20 {
		return fmt.Errorf("битая или слишком большая картинка: %s", name)
	}
	if _, _, err := image.Decode(bytes.NewReader(b)); err != nil {
		return fmt.Errorf("битая картинка %s: %w", name, err)
	}
	return nil
}
