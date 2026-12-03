package zapret

import (
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Р-11: the exclusion is inserted at token level, immediately after the
// --ipset= field — in Zapret2 bodies the section separator --new sits
// inside the same line, and an end-of-line insert would land the
// exclusion in the next section.
func TestInsertIpsetExclude(t *testing.T) {
	arg := "--ipset-exclude=X"
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"no ipset", []string{"--filter-tcp=443", "--new"}, []string{"--filter-tcp=443", "--new"}},
		{"ipset before inline --new",
			[]string{"--filter-tcp=443", "--ipset=a.txt", "--payload=x", "--new"},
			[]string{"--filter-tcp=443", "--ipset=a.txt", arg, "--payload=x", "--new"}},
		{"ipset last", []string{"--ipset=a.txt"}, []string{"--ipset=a.txt", arg}},
		{"exclude itself is not ipset", []string{"--ipset-exclude=y"}, []string{"--ipset-exclude=y"}},
		{"at-file form", []string{"--ipset=@a.txt", "--new"}, []string{"--ipset=@a.txt", arg, "--new"}},
	}
	for _, c := range cases {
		got := insertIpsetExclude(append([]string{}, c.in...), arg)
		if strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// НБ1: every body section carrying --ipset= gets its own exclusion, and
// the file is materialized by the builder itself — validation right
// after the build (the checkBody path) must not flag it as missing.
func TestBuildArgsIpsetExcludeMaterialized(t *testing.T) {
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
		t.Fatal("exclude file was not materialized by buildArgs")
	}
	if err := validateArgs(args); err != nil {
		t.Fatalf("validateArgs after build: %v", err)
	}
}

// Zapret2 funnel: the same insertion against a multi-token line whose
// --new is inline at the end.
func TestBuild2ArgsIpsetExclude(t *testing.T) {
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
