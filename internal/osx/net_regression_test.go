package osx

import (
	"strings"
	"testing"
)

func TestRedactArgs(t *testing.T) {
	out := strings.Join(redactArgs([]string{"--secret", "abc123", "--password=xyz", "-p", "443"}), " ")
	if strings.Contains(out, "abc123") || strings.Contains(out, "xyz") {
		t.Fatalf("secret leaked: %s", out)
	}
	if !strings.Contains(out, "443") {
		t.Fatalf("non-secret arg lost: %s", out)
	}
}
