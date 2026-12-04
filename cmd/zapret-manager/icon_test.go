package main

import (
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
func TestAppIcoSizes(t *testing.T) {
	b, err := os.ReadFile("app.ico")
	if err != nil {
		t.Fatalf("app.ico: %v", err)
	}
	if len(b) < 6 || binary.LittleEndian.Uint16(b[0:2]) != 0 || binary.LittleEndian.Uint16(b[2:4]) != 1 {
		t.Fatal("app.ico: не заголовок ICO")
	}
	n := int(binary.LittleEndian.Uint16(b[4:6]))
	got := map[int]bool{}
	for i := 0; i < n; i++ {
		e := 6 + i*16
		if e+16 > len(b) {
			t.Fatal("app.ico: обрезанная запись")
		}
		w := int(b[e])
		if w == 0 {
			w = 256
		}
		got[w] = true
	}
	for _, want := range []int{16, 24, 32, 48, 64, 256} {
		if !got[want] {
			t.Errorf("app.ico: нет размера %d (есть %v)", want, got)
		}
	}
}
