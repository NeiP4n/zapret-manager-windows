package main

import (
	"bytes"
	"encoding/binary"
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
// stay PNG. The builder is hidden_files/icon-build/make_icons.py.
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
		isPNG := bytes.HasPrefix(blob, icoPNGMagic)
		if w <= icoBMPMaxSize {
			if isPNG || binary.LittleEndian.Uint32(blob[0:4]) != 40 {
				t.Errorf("%s: размер %d должен быть BMP/DIB (заголовок 40), а не PNG", name, w)
			}
		} else if w == 256 && !isPNG {
			t.Errorf("%s: размер 256 должен быть PNG", name)
		}
	}
	for _, want := range []int{16, 24, 32, 48, 64, 256} {
		if !got[want] {
			t.Errorf("%s: нет размера %d (есть %v)", name, want, got)
		}
	}
}

func TestAppIcoSizes(t *testing.T) { checkIco(t, "app.ico") }

func TestTrayIcoSizes(t *testing.T) { checkIco(t, "tray.ico") }
