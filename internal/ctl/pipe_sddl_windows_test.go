package ctl

import (
	"strings"
	"testing"
)

// IPC-02: interactive users get read+write, never GA (WRITE_DAC).
func TestPipeSDDLLeastPrivilege(t *testing.T) {
	s := pipeSDDL("S-1-5-21-1-2-3-1001")
	if strings.Contains(s, "GA;;;IU") || strings.Contains(s, "GA;;;S-") {
		t.Fatalf("interactive ACE must not be GA: %s", s)
	}
	if !strings.Contains(s, "GRGW;;;IU") || !strings.Contains(s, "GA;;;SY") {
		t.Fatalf("unexpected SDDL: %s", s)
	}
}
