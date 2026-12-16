package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestAppearanceLocalPolicy(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "192.168.1.2", "fd00::1"} {
		ip := netip.MustParseAddr(raw)
		if appearanceMediaIPAllowed(ip, false, false) || !appearanceMediaIPAllowed(ip, true, false) {
			t.Errorf("local policy: %s", raw)
		}
	}
	fake := netip.MustParseAddr("198.18.1.2")
	if appearanceMediaIPAllowed(fake, false, false) || !appearanceMediaIPAllowed(fake, false, true) {
		t.Fatal("synthetic address policy")
	}
	for _, raw := range []string{"169.254.169.254", "0.0.0.0", "224.0.0.1", "100.64.0.1"} {
		if appearanceMediaIPAllowed(netip.MustParseAddr(raw), true, true) {
			t.Errorf("reserved address allowed: %s", raw)
		}
	}
}

func TestAppearanceDownloadLocalOptIn(t *testing.T) {
	image := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(image)
	}))
	defer server.Close()
	if _, err := downloadAppearanceMedia(server.URL); err == nil {
		t.Fatal("local address accepted without permission")
	}
	got, err := downloadAppearanceMedia(server.URL, true)
	if err != nil || !bytes.Equal(got, image) {
		t.Fatalf("local download: %v", err)
	}
}

func TestAppearanceLocalPermissionDoesNotFollowRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	if _, err := downloadAppearanceMedia(source.URL, true); err == nil {
		t.Fatal("local permission followed a different origin")
	}
}
