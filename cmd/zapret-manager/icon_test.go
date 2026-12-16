package main

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"os"
	"testing"
)

// Package 1.3.7 (D2): app.ico is the source art for the exe's Win32
// icon resource (build.sh feeds it to rsrc). Shortcuts render 32/48px,
// the tray and large views want the rest of the ladder — the file
// must carry the full size set, or some surface falls back to a
// blurry upscale. The art itself since 1.3.8 is the user's design —
// an orange rounded square with a white bold Z, drawn programmatically
// in every size (tray.ico carries the same art for the embedded copy).
//
// Package 1.3.16: the ENTRY FORMATS are pinned too. Up to 1.3.15 all
// nine entries were PNG-compressed; parts of the Windows 10 shell
// handle small PNG entries badly, so sizes <= 48 must be classic
// BMP/DIB entries (a BITMAPINFOHEADER, 40) and only the big sizes
// stay PNG. The builder is tools/icon-build/make_icons.py.
var icoPNGMagic = []byte{0x89, 'P', 'N', 'G'}

const icoBMPMaxSize = 48 // sizes up to this must be BMP/DIB entries

func checkIco(t *testing.T, name string) {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if len(b) < 6 || binary.LittleEndian.Uint16(b[0:2]) != 0 || binary.LittleEndian.Uint16(b[2:4]) != 1 {
		t.Fatalf("%s: не заголовок ICO", name)
	}
	n := int(binary.LittleEndian.Uint16(b[4:6]))
	got := map[int]bool{}
	for i := 0; i < n; i++ {
		e := 6 + i*16
		if e+16 > len(b) {
			t.Fatalf("%s: обрезанная запись", name)
		}
		w := int(b[e])
		if w == 0 {
			w = 256
		}
		got[w] = true
		size := int(binary.LittleEndian.Uint32(b[e+8 : e+12]))
		off := int(binary.LittleEndian.Uint32(b[e+12 : e+16]))
		if off+size > len(b) || size < 4 {
			t.Fatalf("%s: запись %d выходит за файл", name, w)
		}
		blob := b[off : off+size]
		if eWidth := int(b[e+1]); eWidth != int(b[e]) {
			t.Fatalf("%s: non-square resource %d x %d", name, w, eWidth)
		}
		if binary.LittleEndian.Uint16(b[e+6:e+8]) != 32 {
			t.Fatalf("%s: %d is not 32 bpp", name, w)
		}
		isPNG := bytes.HasPrefix(blob, icoPNGMagic)
		if w <= icoBMPMaxSize {
			if isPNG || binary.LittleEndian.Uint32(blob[0:4]) != 40 {
				t.Errorf("%s: размер %d должен быть BMP/DIB (заголовок 40), а не PNG", name, w)
			}
		} else if !isPNG {
			t.Errorf("%s: размер %d должен быть PNG", name, w)
		}
		checkIconAlpha(t, name, w, blob, isPNG)
	}
	for _, want := range []int{16, 20, 24, 28, 32, 36, 40, 44, 48, 56, 64, 72, 80, 96, 128, 256} {
		if !got[want] {
			t.Errorf("%s: нет размера %d (есть %v)", name, want, got)
		}
	}
}

func TestAppIcoSizes(t *testing.T) { checkIco(t, "app.ico") }

func TestTrayIcoSizes(t *testing.T) { checkIco(t, "tray.ico") }

// A 32-bit DIB uses bottom-up BGRA followed by a DWORD-aligned, 1-bit AND
// mask. Both must agree on every transparent pixel, including the corners.
func checkIconAlpha(t *testing.T, name string, w int, blob []byte, isPNG bool) {
	t.Helper()
	partial, opaque := 0, 0
	check := func(x, y int, r, g, b, a uint8) {
		if a == 0 && (r != 0 || g != 0 || b != 0) {
			t.Fatalf("%s %d: nonzero RGB at transparent pixel", name, w)
		}
		if (x == 0 || y == 0 || x == w-1 || y == w-1) && a != 0 {
			t.Fatalf("%s %d: clipped alpha border", name, w)
		}
		if a > 0 && a < 255 {
			partial++
		}
		if a == 255 {
			opaque++
		}
	}
	if isPNG {
		im, err := png.Decode(bytes.NewReader(blob))
		if err != nil {
			t.Fatal(err)
		}
		if im.Bounds().Dx() != w || im.Bounds().Dy() != w {
			t.Fatalf("%s %d: wrong PNG dimensions", name, w)
		}
		for y := 0; y < w; y++ {
			for x := 0; x < w; x++ {
				c := im.At(x, y)
				r, g, b, a := c.RGBA()
				// Raw NRGBA is needed to validate RGB of fully transparent pixels.
				if n, ok := c.(color.NRGBA); ok {
					check(x, y, n.R, n.G, n.B, n.A)
				} else {
					check(x, y, uint8(r>>8), uint8(g>>8), uint8(b>>8), uint8(a>>8))
				}
			}
		}
	} else {
		stride := ((w + 31) / 32) * 4
		if len(blob) != 40+w*w*4+stride*w ||
			binary.LittleEndian.Uint32(blob[4:8]) != uint32(w) ||
			binary.LittleEndian.Uint32(blob[8:12]) != uint32(2*w) ||
			binary.LittleEndian.Uint16(blob[12:14]) != 1 ||
			binary.LittleEndian.Uint16(blob[14:16]) != 32 ||
			binary.LittleEndian.Uint32(blob[16:20]) != 0 {
			t.Fatalf("%s %d: invalid 32-bit DIB", name, w)
		}
		for row := 0; row < w; row++ {
			for x := 0; x < w; x++ {
				i := 40 + 4*(row*w+x)
				b, g, r, a := blob[i], blob[i+1], blob[i+2], blob[i+3]
				masked := blob[40+w*w*4+row*stride+x/8]&(0x80>>uint(x%8)) != 0
				if masked != (a == 0) {
					t.Fatalf("%s %d: AND/alpha mismatch at %d,%d", name, w, x, row)
				}
				check(x, row, r, g, b, a)
			}
		}
	}
	if partial == 0 || opaque == 0 {
		t.Fatalf("%s %d: missing antialiasing or opaque artwork", name, w)
	}
}

func TestAllTrayIconVariantsAlpha(t *testing.T) {
	for _, name := range []string{"../../internal/app/icons/blue.ico", "../../internal/app/icons/graphite.ico"} {
		t.Run(name, func(t *testing.T) { checkIco(t, name) })
	}
	app, err := os.ReadFile("app.ico")
	if err != nil {
		t.Fatal(err)
	}
	tray, err := os.ReadFile("tray.ico")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(app, tray) {
		t.Fatal("classic app and tray art differ")
	}
}
