package main

import (
	"os"
	"reflect"
	"testing"
)

func TestReplaceTrayIconContract(t *testing.T) {
	for _, tc := range []struct {
		name, requested, want string
		loaded                uintptr
		published, changed    bool
		destroy               []uintptr
	}{
		{"unchanged", "classic", "classic", 2, true, false, nil},
		{"unknown", "", "classic", 2, true, false, nil},
		{"load failure", "blue", "classic", 0, true, false, nil},
		{"publish failure", "blue", "classic", 2, false, false, []uintptr{2}},
		{"success", "blue", "blue", 2, true, true, []uintptr{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var destroyed []uintptr
			id, h, changed := replaceTrayIcon("classic", 1, tc.requested, func(string) uintptr { return tc.loaded },
				func(uintptr) bool { return tc.published }, func(h uintptr) { destroyed = append(destroyed, h) })
			wantHandle := uintptr(1)
			if tc.changed {
				wantHandle = 2
			}
			if id != tc.want || h != wantHandle || changed != tc.changed || !reflect.DeepEqual(destroyed, tc.destroy) {
				t.Fatalf("id=%q handle=%d changed=%v destroyed=%v", id, h, changed, destroyed)
			}
		})
	}
}

func TestAlternateTrayIconResources(t *testing.T) {
	for _, id := range []string{"blue", "graphite"} {
		data, err := os.ReadFile("../../internal/app/icons/" + id + ".ico")
		if err != nil {
			t.Fatal(err)
		}
		images := trayIconResources(data, 32)
		if len(images) != 16 || len(images[0]) < 40 || images[0][0] != 40 {
			t.Fatalf("%s: invalid or missing preferred DIB: %d resources", id, len(images))
		}
	}
}
