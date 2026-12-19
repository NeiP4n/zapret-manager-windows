package web

import (
	"github.com/zapretmanager/zmwin/internal/app"
	"testing"
)

func TestCustomTypographyAndLayoutValidation(t *testing.T) {
	p := app.ThemePalette{Font: "custom", CustomFont: "Segoe UI", FontSize: 16, LineHeight: 160, LetterSpacing: 1, BlockLayout: "stretch"}
	if err := validateThemePalette(p); err != nil {
		t.Fatal(err)
	}
	p.FontSize = 100
	if validateThemePalette(p) == nil {
		t.Fatal("accepted invalid font size")
	}
	p.FontSize = 16
	p.BlockLayout = "unknown"
	if validateThemePalette(p) == nil {
		t.Fatal("accepted invalid block layout")
	}
}
