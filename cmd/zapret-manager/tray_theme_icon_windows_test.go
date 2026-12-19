package main

import "testing"

func TestTrayClassicNativeResource(t *testing.T) {
	for _, size := range []int{16, 24, 32, 48} {
		data, err := trayClassicPNG("#36a8e0", size)
		if err != nil {
			t.Fatal(err)
		}
		h := trayResourceHandle(data, size)
		if h == 0 {
			t.Fatalf("Windows rejected %d px PNG icon", size)
		}
		procDestroyIcon.Call(h)
	}
}
