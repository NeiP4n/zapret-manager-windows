package app

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestWriteFileAtomicConcurrentSameTarget(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- WriteFileAtomic(p, []byte(`{"ok":true}`))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != `{"ok":true}` {
		t.Fatalf("content %q err %v", b, err)
	}
}

func TestCorruptSettingsPreserved(t *testing.T) {
	useUIModeTestBase(t)
	if err := os.MkdirAll(filepath.Dir(settingsPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	ReloadSettings()
	_ = S()
	b, err := os.ReadFile(settingsPath() + ".corrupt")
	if err != nil || string(b) != "{broken" {
		t.Fatalf("corrupt backup %q err %v", b, err)
	}
}

func TestWaitJobsAndBusyOrphan(t *testing.T) {
	release := make(chan struct{})
	if err := StartJob("core1_wait", "core1", func(j *Job) error {
		<-release
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if WaitJobs(20 * time.Millisecond) {
		t.Fatal("WaitJobs returned while job running")
	}
	close(release)
	if !WaitJobs(2 * time.Second) {
		t.Fatal("WaitJobs did not return after job finished")
	}
}
