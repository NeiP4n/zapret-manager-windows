package osx

import "testing"

// proc_log name must not escape the logs directory.
func TestTailLogRejectsTraversal(t *testing.T) {
	for _, name := range []string{"", "../state/token", "..\\state\\token", "a/b", "a.b", "a b", "manager.log"} {
		if got := TailLog(name, 10); got != nil {
			t.Fatalf("TailLog(%q)=%v want nil", name, got)
		}
	}
}
