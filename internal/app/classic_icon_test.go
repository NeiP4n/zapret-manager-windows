package app

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"
)

func TestClassicIconZHasNoProtrudingEnds(t *testing.T) {
	data, err := ClassicIconPNG("#00ff00", 256)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	ink := color.NRGBA{G: 255, A: 255}
	for _, p := range []struct {
		x, y    int
		wantInk bool
	}{
		{75, 79, true}, {180, 79, true}, {128, 128, true}, {75, 178, true}, {180, 178, true},
		{65, 178, false}, {191, 79, false}, {68, 153, false}, {188, 103, false},
	} {
		got := color.NRGBAModel.Convert(img.At(p.x, p.y)).(color.NRGBA)
		if (got == ink) != p.wantInk {
			t.Errorf("pixel (%d,%d) = %v, want ink %v", p.x, p.y, got, p.wantInk)
		}
	}
}
