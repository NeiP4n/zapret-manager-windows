package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestCustomIconICO(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 20; y < 236; y++ {
		for x := 20; x < 236; x++ {
			im.SetNRGBA(x, y, color.NRGBA{R: 220, G: 100, B: 70, A: 255})
		}
	}
	var p bytes.Buffer
	if err := png.Encode(&p, im); err != nil {
		t.Fatal(err)
	}
	ico, err := CustomIconICO(p.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(ico[4:6]) != 12 {
		t.Fatal("missing sizes")
	}
	off := binary.LittleEndian.Uint32(ico[18:22])
	if binary.LittleEndian.Uint32(ico[off:off+4]) != 40 {
		t.Fatal("expected DIB")
	}
	if _, err = CustomIconICO([]byte("bad")); err == nil {
		t.Fatal("accepted invalid image")
	}
}
