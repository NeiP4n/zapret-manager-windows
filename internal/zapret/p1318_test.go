package zapret

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// 1.3.18: the «Через VPN» bucket's domains join unscoped builds as
// a --hostlist-exclude in every section (the bucket outranks
// Zapret in the «Только Zapret» mode too), and a scoped Zapret2
// build with no shrinkable section surfaces errScopeNoSections —
// the error Restart2 now stops a running winws2 on.

func TestInsertHostlistExcludeEverywhere(t *testing.T) {
	in := []string{
		"--filter-tcp=443", "--hostlist=a.txt", "--dpi-desync=fake",
		"--new",
		"--filter-udp=443", "--dpi-desync=fake", // no hostlist: after the first field
		"--new",
		"--filter-tcp=80", "--hostlist-exclude=user.txt", "--dpi-desync=fake", // own exclude: section skipped
	}
	arg := "--hostlist-exclude=VPNX"
	got := insertHostlistExcludeEverywhere(in, arg)
	want := []string{
		"--filter-tcp=443", "--hostlist=a.txt", arg, "--dpi-desync=fake",
		"--new",
		"--filter-udp=443", arg, "--dpi-desync=fake",
		"--new",
		"--filter-tcp=80", arg, "--hostlist-exclude=user.txt", "--dpi-desync=fake",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	// A section already carrying this arg is left alone.
	if out := insertHostlistExcludeEverywhere(got, arg); strings.Join(out, " ") != strings.Join(want, " ") {
		t.Fatalf("повторная вставка: %v", out)
	}
}

func TestBuildArgsVPNHostlistExclude(t *testing.T) {
	scopeTestBase(t)
	defer func() { _ = os.Remove(VPNHostlistExcludePath()) }()
	body := []string{
		"--filter-tcp=443 --hostlist=zapret-hosts-google.txt --dpi-desync=fake",
		"--new",
		"--filter-tcp=80,443 --dpi-desync-any-protocol=1",
	}
	// No file: no insertion.
	args, err := buildArgs(body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(args, " "), "--hostlist-exclude="+VPNHostlistExcludePath()) {
		t.Fatalf("вставки без файла быть не должно: %v", args)
	}
	// File present: every section carries it.
	if err := app.WriteText(VPNHostlistExcludePath(), "example.org\n"); err != nil {
		t.Fatal(err)
	}
	args, err = buildArgs(body)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(strings.Join(args, " "), "--hostlist-exclude="+VPNHostlistExcludePath()); n != 2 {
		t.Fatalf("вставок %d, want 2: %v", n, args)
	}
	// Scoped mode needs the exclusion too: partial suffix overlap.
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
	if !strings.Contains(strings.Join(args, " "), "--hostlist-exclude="+VPNHostlistExcludePath()) {
		t.Fatalf("в scoped-сборке исключение обязательно: %v", args)
	}
}

func TestBuild2ArgsScopeNoSections(t *testing.T) {
	p7State(t)
	// The optional YouTube profile has its own hostlist and would give the
	// scope builder a section even when the tested body has none.
	app.Update(func(s *app.Settings) { s.YoutubeWS = "off" })
	defer func() {
		_ = os.Remove(ScopeHostlistPath())
		_ = os.Remove(ScopeIpsetPath())
	}()
	if err := app.WriteText(ScopeHostlistPath(), "youtube.com\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(ScopeIpsetPath(), ""); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(body2Path(), "--filter-tcp=80,443 --dpi-desync=fake\n"); err != nil {
		t.Fatal(err)
	}
	if err := ports2KV.Save(&Ports2{TCP: "80,443", UDP: "443", Manual: true}); err != nil {
		t.Fatal(err)
	}
	_, err := build2Args()
	if !errors.Is(err, errScopeNoSections) {
		t.Fatalf("catch-all тело при scope: %v", err)
	}
}
