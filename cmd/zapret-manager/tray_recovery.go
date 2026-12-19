package main

import (
	"encoding/binary"
	"sort"
)

const (
	nimAdd    = 0
	nimModify = 1
)

// syncTrayRegistration maintains a single HWND/UID registration. An
// ADD that once succeeded is not evidence that the icon still exists.
// A taskbar recreation invalidates it immediately; the periodic
// MODIFY detects a lost icon even when the broadcast was missed.
// ADD can also fail if the icon is already present (e.g. DPI change).
func syncTrayRegistration(added, shellRecreated bool, notify func(uint32) bool) bool {
	if added && !shellRecreated && notify(nimModify) {
		return true
	}
	if notify(nimAdd) {
		return true
	}
	return notify(nimModify)
}

// trayIconResources orders ICO frames for the requested physical pixel size.
// An exact frame avoids shell resampling; on ties prefer the larger image.
func trayIconResources(data []byte, target int) [][]byte {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[:2]) != 0 ||
		binary.LittleEndian.Uint16(data[2:4]) != 1 {
		return nil
	}
	if target <= 0 {
		target = 16
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	dirEnd := 6 + 16*count
	if dirEnd > len(data) {
		return nil
	}
	type candidate struct {
		image []byte
		rank  int
	}
	var candidates []candidate
	for i := 0; i < count; i++ {
		e := data[6+i*16 : 6+(i+1)*16]
		size := uint64(binary.LittleEndian.Uint32(e[8:12]))
		off := uint64(binary.LittleEndian.Uint32(e[12:16]))
		if size < 4 || off < uint64(dirEnd) || off+size > uint64(len(data)) || e[0] != e[1] {
			continue
		}
		image := data[int(off):int(off+size)]
		width := int(e[0])
		if width == 0 {
			width = 256
		}
		delta := width - target
		rank := delta * 2
		if delta < 0 {
			rank = -delta*2 + 1
		}
		candidates = append(candidates, candidate{image, rank})
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].rank < candidates[j].rank })
	var images [][]byte
	for _, c := range candidates {
		images = append(images, c.image)
	}
	return images
}
