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

// trayIconResources returns valid ICO image blobs, preferring small
// classic DIBs close to 32 pixels over the 256px PNG entry. Fallbacks
// remain available if the native loader cannot decode the first one.
func trayIconResources(data []byte) [][]byte {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[:2]) != 0 ||
		binary.LittleEndian.Uint16(data[2:4]) != 1 {
		return nil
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
		if size < 4 || off < uint64(dirEnd) || off+size > uint64(len(data)) {
			continue
		}
		image := data[int(off):int(off+size)]
		width := int(e[0])
		if width == 0 {
			width = 256
		}
		rank := width - 32
		if rank < 0 {
			rank = -rank
		}
		if binary.LittleEndian.Uint32(image[:4]) != 40 {
			rank += 1024
		}
		candidates = append(candidates, candidate{image, rank})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].rank < candidates[j].rank
	})
	var images [][]byte
	for _, c := range candidates {
		images = append(images, c.image)
	}
	return images
}
