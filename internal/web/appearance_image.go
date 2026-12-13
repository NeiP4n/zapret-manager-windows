package web

import (
	"bytes"
	"encoding/binary"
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
	if ext == ".webp" {
		// The standard library has no WebP decoder. Check its RIFF envelope
		// and chunk boundaries; do not claim full decoding of WebP pixels.
		if len(b) < 20 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" || uint64(binary.LittleEndian.Uint32(b[4:8]))+8 != uint64(len(b)) {
			return fmt.Errorf("битый WebP: %s", name)
		}
		found := false
		for off := uint64(12); off < uint64(len(b)); {
			if off+8 > uint64(len(b)) {
				return fmt.Errorf("битый WebP: %s", name)
			}
			tag := string(b[off : off+4])
			n := uint64(binary.LittleEndian.Uint32(b[off+4 : off+8]))
			if off+8+n+(n%2) > uint64(len(b)) {
				return fmt.Errorf("битый WebP: %s", name)
			}
			if (tag == "VP8 " || tag == "VP8L" || tag == "ANMF") && n > 0 {
				found = true
			}
			off += 8 + n + (n % 2)
		}
		if !found {
			return fmt.Errorf("WebP без изображения: %s", name)
		}
		return nil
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
