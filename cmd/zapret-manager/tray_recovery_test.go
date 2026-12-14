package main

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestTrayRegistrationRecovery(t *testing.T) {
	for _, tc := range []struct {
		name      string
		added     bool
		recreated bool
		answers   []bool
		calls     []uint32
		want      bool
	}{
		{"initial ADD", false, false, []bool{true}, []uint32{nimAdd}, true},
		{"shell not ready", false, false, []bool{false, false}, []uint32{nimAdd, nimModify}, false},
		{"existing icon", true, false, []bool{true}, []uint32{nimModify}, true},
		{"TaskbarCreated after success", true, true, []bool{true}, []uint32{nimAdd}, true},
		{"missed TaskbarCreated", true, false, []bool{false, true}, []uint32{nimModify, nimAdd}, true},
		{"recreation not ready", true, true, []bool{false, false}, []uint32{nimAdd, nimModify}, false},
		{"poll after shell disappeared", true, false, []bool{false, false, false}, []uint32{nimModify, nimAdd, nimModify}, false},
		{"duplicate creation or DPI change", true, true, []bool{false, true}, []uint32{nimAdd, nimModify}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []uint32
			got := syncTrayRegistration(tc.added, tc.recreated, func(cmd uint32) bool {
				calls = append(calls, cmd)
				if len(calls) > len(tc.answers) {
					t.Fatalf("unexpected call: %v", calls)
				}
				return tc.answers[len(calls)-1]
			})
			if got != tc.want || !slices.Equal(calls, tc.calls) {
				t.Fatalf("registered=%v, calls=%v; want %v, %v", got, calls, tc.want, tc.calls)
			}
		})
	}
}

func TestTrayRegistrationRetriesAfterLostShell(t *testing.T) {
	ready, present := true, false
	notify := func(cmd uint32) bool {
		if !ready {
			return false
		}
		switch cmd {
		case nimAdd:
			if present {
				return false
			}
			present = true
			return true
		case nimModify:
			return present
		}
		t.Fatalf("unexpected command %d", cmd)
		return false
	}
	added := syncTrayRegistration(false, false, notify)
	if !added || !present {
		t.Fatal("initial registration failed")
	}
	ready, present = false, false
	added = syncTrayRegistration(added, true, notify)
	if added {
		t.Fatal("stale registration survived shell loss")
	}
	ready = true
	added = syncTrayRegistration(added, false, notify)
	if !added || !present {
		t.Fatal("poll did not recover when Explorer became ready")
	}
}

func TestTrayIconResourceOrderAndBounds(t *testing.T) {
	// Deliberately put the largest PNG first and use unaligned offsets.
	// The invalid directory entry must not produce an out-of-bounds slice.
	data := make([]byte, 6+4*16+15)
	binary.LittleEndian.PutUint16(data[2:4], 1)
	binary.LittleEndian.PutUint16(data[4:6], 4)
	for i, w := range []byte{0, 16, 32, 48} {
		e := data[6+i*16 : 6+(i+1)*16]
		e[0], e[1] = w, w
		binary.LittleEndian.PutUint32(e[8:12], 5)
		binary.LittleEndian.PutUint32(e[12:16], uint32(70+i*5))
		if i == 3 {
			break
		}
		p := data[70+i*5 : 75+i*5]
		if i == 0 {
			copy(p, []byte{0x89, 'P', 'N', 'G', 0})
		} else {
			binary.LittleEndian.PutUint32(p[:4], 40)
			p[4] = w
		}
	}
	images := trayIconResources(data)
	if len(images) != 3 || images[0][4] != 32 || images[1][4] != 16 || images[2][0] != 0x89 {
		t.Fatalf("incorrect resource preference: %v", images)
	}
	if got := trayIconResources(data[:10]); len(got) != 0 {
		t.Fatalf("truncated directory accepted: %v", got)
	}
}
