package zapret

import (
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Р-11 + 1.3.17: the exclusion is inserted at token level into EVERY
// section — immediately after the section's --ipset= field when it has
// one, otherwise right after the section's first field. In Zapret2
// bodies the section separator --new sits inside the same line, and an
// end-of-line insert would land the exclusion in the next section;
// until 1.3.17 sections without --ipset (the whole winws1 contour)
// silently got no exclusion at all.
func TestInsertExcludeEverywhere(t *testing.T) {
	arg := "--ipset-exclude=X"
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"no ipset: after first field", []string{"--filter-tcp=443", "--new"}, []string{"--filter-tcp=443", arg, "--new"}},
		{"ipset before inline --new",
			[]string{"--filter-tcp=443", "--ipset=a.txt", "--payload=x", "--new"},
			[]string{"--filter-tcp=443", "--ipset=a.txt", arg, "--payload=x", "--new"}},
		{"ipset last", []string{"--ipset=a.txt"}, []string{"--ipset=a.txt", arg}},
		{"exclude itself is not ipset", []string{"--ipset-exclude=y"}, []string{"--ipset-exclude=y", arg}},
		{"at-file form", []string{"--ipset=@a.txt", "--new"}, []string{"--ipset=@a.txt", arg, "--new"}},
		{"two sections, both served",
			[]string{"--filter-tcp=443", "--ipset=a.txt", "--new", "--filter-udp=443", "--hostlist=x"},
			[]string{"--filter-tcp=443", "--ipset=a.txt", arg, "--new", "--filter-udp=443", arg, "--hostlist=x"}},
		{"own exclude in second section only",
			[]string{"--filter-tcp=443", "--new", "--ipset-exclude=y", "--filter-udp=443"},
			[]string{"--filter-tcp=443", arg, "--new", "--ipset-exclude=y", arg, "--filter-udp=443"}},
		{"empty", []string{}, []string{}},
		{"lone separator", []string{"--new"}, []string{"--new"}},
	}
	for _, c := range cases {
		got := insertExcludeEverywhere(append([]string{}, c.in...), arg)
		if strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Every section must get the already-published exclusion. Building
// arguments must never manufacture missing routing policy files.
func TestBuildArgsIpsetExcludeMaterialized(t *testing.T) {
	scopeTestBase(t)
	publishTestPolicy(t, RoutingPolicyFiles{IPExclude: "198.18.0.1/16\n"})
	body := []string{
		"--wf-tcp=443",
		"#sec1",
		"--filter-tcp=443",
		"--ipset=ipset-all.txt",
		"--new",
		"#sec2",
		"--filter-udp=443",
		"--ipset=ipset-all.txt",
	}
	args, err := buildArgs(body)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for i, a := range args {
		if strings.HasPrefix(a, "--ipset=") {
			n++
			if i+1 >= len(args) || !strings.HasPrefix(args[i+1], "--ipset-exclude=") {
				t.Fatalf("arg %d (%s) not followed by --ipset-exclude: %v", i, a, args)
			}
		}
	}
	if n != 2 {
		t.Fatalf("want 2 ipset sections, got %d: %v", n, args)
	}
	if !app.Exists(ForeignExcludePath()) {
		t.Fatal("published exclusion disappeared during build")
	}
	if err := validateArgs(args); err != nil {
		t.Fatalf("validateArgs after build: %v", err)
	}
}

// Zapret2 funnel: the same insertion against a multi-token line whose
// --new is inline at the end.
func TestBuild2ArgsIpsetExclude(t *testing.T) {
	scopeTestBase(t)
	publishTestPolicy(t, RoutingPolicyFiles{IPExclude: "198.18.0.1/16\n"})
	body := "--filter-tcp=443 --ipset=ipset-all.txt --new\n--filter-udp=443 --ipset=ipset-all.txt"
	if err := app.WriteText(body2Path(), body); err != nil {
		t.Fatal(err)
	}
	args, err := build2Args()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for i, a := range args {
		if strings.HasPrefix(a, "--ipset=") {
			n++
			if i+1 >= len(args) || !strings.HasPrefix(args[i+1], "--ipset-exclude=") {
				t.Fatalf("arg %d (%s) not followed by --ipset-exclude: %v", i, a, args)
			}
			// the first section's exclusion must precede its --new
			if n == 1 {
				found := false
				for _, x := range args[i+1:] {
					if x == "--new" {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("first section lost its --new: %v", args)
				}
			}
		}
	}
	if n != 2 {
		t.Fatalf("want 2 ipset lines, got %d: %v", n, args)
	}
}
