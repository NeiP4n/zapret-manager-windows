//go:build linux

package osx

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Package 1.3.12 regression test for the supervisor race that orphaned
// a mihomo on JEKA: concurrent ProcStarts for one name must leave
// exactly ONE live process, and a later ProcStop must leave none —
// including after the watchers have had time to (wrongly) resurrect
// theirs. Real child processes (/bin/sleep) make the orphans visible,
// unlike the Dev simulation.

const raceMarker = "sleep\x00317"

func countMarkedSleeps(t *testing.T) int {
	t.Helper()
	ents, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range ents {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		if strings.Contains(string(b), raceMarker) {
			n++
		}
	}
	return n
}

func TestProcStartConcurrentLeavesOneProcess(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
	oldDev := app.Dev
	app.Dev = false
	defer func() { app.Dev = oldDev }()

	spec := ProcSpec{Name: "testproc1312", Exe: "/bin/sleep", Args: []string{"317"}, Restart: true}
	base := countMarkedSleeps(t)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ProcStart(spec); err != nil {
				t.Errorf("ProcStart: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := countMarkedSleeps(t); got != base+1 {
		t.Fatalf("после конкурентных стартов живых процессов: %d, ожидался %d (сироты супервизора)", got, base+1)
	}
	if !ProcRunning(spec.Name) {
		t.Fatal("зарегистрированный процесс не запущен")
	}

	ProcStop(spec.Name)
	deadline := time.Now().Add(3 * time.Second)
	for countMarkedSleeps(t) != base && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if got := countMarkedSleeps(t); got != base {
		t.Fatalf("после стопа живых процессов: %d, ожидался %d", got, base)
	}
	// Watchers poll every second with a 2 s backoff: give a stale one
	// every chance to resurrect its process — none may.
	time.Sleep(4 * time.Second)
	if got := countMarkedSleeps(t); got != base {
		t.Fatalf("watch воскресил процесс после стопа: живых %d, ожидался %d", got, base)
	}
}
