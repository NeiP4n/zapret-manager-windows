package main

import (
	"bytes"
	"fmt"
	"github.com/zapretmanager/zmwin/internal/app"
	"io"
	"strings"
	"testing"
)

func TestLocalCommands(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{{nil, "Zapret Console"}, {[]string{"--help"}, "components"}, {[]string{"--version"}, app.Version}} {
		var out, errOut bytes.Buffer
		if code := run(tt.args, &out, &errOut, func() bool { t.Fatal("admin check on local command"); return false }, func(string, io.Writer) error { t.Fatal("API on local command"); return nil }); code != 0 || !strings.Contains(out.String(), tt.want) || errOut.Len() != 0 {
			t.Fatalf("code=%d out=%q err=%q", code, &out, &errOut)
		}
	}
}
func TestQueriesRequireAdminAndAreAllowlisted(t *testing.T) {
	for _, tt := range []struct {
		args   []string
		admin  bool
		code   int
		called bool
	}{{[]string{"jobs", "--json"}, true, 0, true}, {[]string{"jobs"}, false, 1, false}, {[]string{"status", "--enable"}, true, 2, false}, {[]string{"install"}, true, 2, false}} {
		var out, errOut bytes.Buffer
		called := false
		code := run(tt.args, &out, &errOut, func() bool { return tt.admin }, func(cmd string, w io.Writer) error {
			called = true
			if cmd != "jobs" {
				t.Fatalf("unexpected query %q", cmd)
			}
			_, err := fmt.Fprint(w, "{}")
			return err
		})
		if code != tt.code || called != tt.called {
			t.Fatalf("%v: code %d called %v, output %q", tt.args, code, called, &errOut)
		}
	}
}
