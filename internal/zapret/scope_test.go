package zapret

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// 1.3.17 (second report): in the «Только VPN» / «Напрямую» traffic
// modes the strategy must shrink to the «Через Zapret» bucket —
// catch-all sections dropped, kept sections re-pointed at the scope
// lists — and an empty bucket must refuse the start honestly.

func TestScopeSections(t *testing.T) {
	in := []string{
		"--filter-tcp=443", "--hostlist=old.txt", "--dpi-desync=fake",
		"--new",
		"--filter-tcp=80,443", "--dpi-desync-any-protocol=1", // catch-all: dropped
		"--new",
		"--filter-udp=443", "--hostlist=old2.txt", "--ipset=rkn.txt", "--dpi-desync=fake",
		"--new",
		"--filter-tcp=443", "--ipset=rkn2.txt", "--dpi-desync=fake", // ipset-only: re-pointed
	}
	got := scopeSections(in, "HL", "IP")
	want := []string{
		"--filter-tcp=443", "--hostlist=HL", "--dpi-desync=fake",
		"--new",
		"--filter-tcp=443", "--ipset=IP", "--dpi-desync=fake",
		"--new",
		"--filter-udp=443", "--hostlist=HL", "--dpi-desync=fake",
		"--new",
		"--filter-udp=443", "--ipset=IP", "--dpi-desync=fake",
		"--new",
		"--filter-tcp=443", "--ipset=IP", "--dpi-desync=fake",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	// Hostlist-only scope: an ipset-only section drops, and a kept
	// section's own ipset is stripped — it must not leak past the bucket.
	got = scopeSections(in, "HL", "")
	want = []string{
		"--filter-tcp=443", "--hostlist=HL", "--dpi-desync=fake",
		"--new",
		"--filter-udp=443", "--hostlist=HL", "--dpi-desync=fake",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("hostlist-only: got %v\nwant %v", got, want)
	}
	if out := scopeSections([]string{"--filter-tcp=443", "--dpi-desync=fake"}, "HL", "IP"); len(out) != 0 {
		t.Fatalf("catch-all only must vanish, got %v", out)
	}
}

func scopeTestBase(t *testing.T) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
	t.Cleanup(func() {
		_ = os.Remove(ScopeHostlistPath())
		_ = os.Remove(ScopeIpsetPath())
	})
	_ = os.Remove(ScopeHostlistPath())
	_ = os.Remove(ScopeIpsetPath())
}

func TestScopeGateStates(t *testing.T) {
	scopeTestBase(t)
	if err := checkScope(); err != nil {
		t.Fatalf("без scope-файлов старт должен быть разрешён: %v", err)
	}
	if err := app.WriteText(ScopeHostlistPath(), ""); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(ScopeIpsetPath(), ""); err != nil {
		t.Fatal(err)
	}
	if err := checkScope(); !errors.Is(err, errScopeEmpty) {
		t.Fatalf("пустой scope должен отказывать: %v", err)
	}
	if err := app.WriteText(ScopeHostlistPath(), "youtube.com\n"); err != nil {
		t.Fatal(err)
	}
	if err := checkScope(); err != nil {
		t.Fatalf("непустой scope должен разрешать: %v", err)
	}
}

func TestBuildArgsScoped(t *testing.T) {
	scopeTestBase(t)
	body := []string{
		"--filter-tcp=443 --hostlist=zapret-hosts-google.txt --dpi-desync=fake",
		"--new",
		"--filter-tcp=80,443 --dpi-desync-any-protocol=1",
	}
	// Unscoped: the full body survives.
	args, err := buildArgs(body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(args, " "), "any-protocol") {
		t.Fatalf("без scope catch-all должен остаться: %v", args)
	}
	// Scoped with an entry: only the hostlist section, re-pointed.
	if err := app.WriteText(ScopeHostlistPath(), "youtube.com\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(ScopeIpsetPath(), ""); err != nil {
		t.Fatal(err)
	}
	args, err = buildArgs(body)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "any-protocol") {
		t.Fatalf("со scope catch-all должен исчезнуть: %v", args)
	}
	if !strings.Contains(joined, "--hostlist="+ScopeHostlistPath()) {
		t.Fatalf("секция не переведена на scope-список: %v", args)
	}
	// Scoped and empty: the honest refusal.
	if err := app.WriteText(ScopeHostlistPath(), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := buildArgs(body); !errors.Is(err, errScopeEmpty) {
		t.Fatalf("пустой scope: %v", err)
	}
}
