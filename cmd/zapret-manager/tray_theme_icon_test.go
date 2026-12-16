package main

import (
	"bytes"
	"image/png"
	"testing"
)

func TestTrayClassicPaletteRendering(t *testing.T) {
	a, err := trayClassicPNG("#ff0000", 24)
	if err != nil {
		t.Fatal(err)
	}
	b, err := trayClassicPNG("#00ff00", 24)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, b) {
		t.Fatal("palette change must change the icon")
	}
	im, err := png.Decode(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	if im.Bounds().Dx() != 24 || im.Bounds().Dy() != 24 {
		t.Fatal(im.Bounds())
	}
	_, _, _, alpha := im.At(0, 0).RGBA()
	if alpha != 0 {
		t.Fatal("corner must be transparent")
	}
}
