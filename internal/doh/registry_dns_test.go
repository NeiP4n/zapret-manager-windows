package doh

import (
	"strings"
	"testing"
)

func TestRegistryDNSPadding(t *testing.T) {
	list, err := decodeAdapterSnapshot("[{\"idx\":1,\"name\":\"LAN\",\"static4\":\"127.0.0.1\\u0000\\u0000\",\"static6\":\"::1\\u0000\"}]")
	if err != nil || len(list) != 1 || list[0].Static4 != "127.0.0.1" || list[0].Static6 != "::1" {
		t.Fatalf("registry padding in backup: %+v %v", list, err)
	}
}

func TestRestoreLegacyDNS(t *testing.T) {
	a := Adapter{Idx: 5, Static4: "127.0.0.1\x00\x00", Static6: "::1\x00"}
	script, err := restoreDNSScript(a)
	if err != nil || !strings.Contains(script, "-ResetServerAddresses") || strings.ContainsRune(script, 0) {
		t.Fatalf("loopback backup: %q %v", script, err)
	}
	a.Static4 += "192.0.2.3\x00,192.0.2.4\x00"
	a.Static6 += " 2001:db8::1\x00"
	script, err = restoreDNSScript(a)
	if err != nil || !strings.Contains(script, "'192.0.2.3','192.0.2.4','2001:db8::1'") || strings.ContainsRune(script, 0) || strings.Contains(script, "127.0.0.1") {
		t.Fatalf("static backup: %q %v", script, err)
	}
	a.Static4 = "bad\x00"
	if script, err := restoreDNSScript(a); err == nil || script != "" {
		t.Fatal("invalid backup must not change DNS")
	}
}
