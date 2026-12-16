package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"fmt"
	"io"
	"os"
	"time"
)

// Capture a real file ID, not path-only Stat information. Windows SameFile
// can otherwise resolve both names lazily after an atomic replacement.
func trayExecutableIdentity(path string) (os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

func trayExecutableChanged(original os.FileInfo, path string) bool {
	if original == nil {
		return false
	}
	current, err := trayExecutableIdentity(path)
	if err != nil {
		return false
	} // transient missing path during replacement
	return !os.SameFile(original, current) || original.Size() != current.Size() || !original.ModTime().Equal(current.ModTime())
}

// Cache identity follows the actual embedded assets, even on a rebuild
// that retains the same semantic version. Hash each complete ICO separately.
func trayCacheIdentity(version string, assets ...[]byte) string {
	h := sha256.New()
	for _, asset := range assets {
		sum := sha256.Sum256(asset)
		_, _ = h.Write(sum[:])
	}
	return fmt.Sprintf("%s/ico-%x", version, h.Sum(nil))
}

func trayAssetsMatch(image []byte, assets ...[]byte) bool {
	if len(assets) == 0 {
		return false
	}
	for _, asset := range assets {
		if len(asset) == 0 || !bytes.Contains(image, asset) {
			return false
		}
	}
	return true
}

type trayExeObservation struct {
	identity os.FileInfo
	replaced bool
}

// Use one open handle for both identity and contents. On initial observation
// compare the in-memory artwork with the installed image: a replacement
// could already have happened before this process registered its tray.
// Read the executable only at initialization or when its identity changes.
func observeTrayExecutable(original os.FileInfo, path string, alreadyHandedOff bool, assets ...[]byte) (trayExeObservation, error) {
	f, err := os.Open(path)
	if err != nil {
		return trayExeObservation{identity: original}, err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil {
		return trayExeObservation{identity: original}, err
	}
	if original != nil && os.SameFile(original, current) && original.Size() == current.Size() && original.ModTime().Equal(current.ModTime()) {
		return trayExeObservation{identity: original}, nil
	}
	// No executable is run here. Verify this is a readable manager build
	// before requesting a handoff, rather than relaunching on a partial file.
	info, err := buildinfo.Read(f)
	if err != nil {
		return trayExeObservation{identity: original}, err
	}
	if info.Path != "github.com/zapretmanager/zmwin/cmd/zapret-manager" {
		return trayExeObservation{identity: original}, fmt.Errorf("установленный файл не является сборкой Zapret Manager")
	}
	if original != nil {
		return trayExeObservation{identity: original, replaced: true}, nil
	}
	const maxImage = 128 << 20
	if current.Size() > maxImage {
		return trayExeObservation{identity: original}, fmt.Errorf("слишком большой EXE для проверки ресурсов")
	}
	image, err := io.ReadAll(io.LimitReader(f, maxImage+1))
	if err != nil {
		return trayExeObservation{identity: original}, err
	}
	if int64(len(image)) != current.Size() {
		return trayExeObservation{identity: original}, fmt.Errorf("EXE изменился во время чтения")
	}
	mismatch := !trayAssetsMatch(image, assets...)
	// A child spawned for a handoff must not recursively respawn if a
	// nonstandard build layout does not contain the exact ICO byte strings.
	if mismatch && !alreadyHandedOff {
		return trayExeObservation{identity: nil, replaced: true}, nil
	}
	return trayExeObservation{identity: current}, nil
}

// Keep the old registration on a failed launch. A successful child waits
// for the old owner to release the mutex before registering its own HICON.
func requestTrayHandoff(replaced, hostAlive bool, start func() error) (bool, error) {
	if !replaced || !hostAlive {
		return false, nil
	}
	if err := start(); err != nil {
		return false, err
	}
	return true, nil
}

// A live SCM service is sufficient evidence for companion liveness. A
// panel probe in this common case only adds traffic and latency.
func trayHostProbe(state func() string, class func(string) int, panel func() bool) (string, bool) {
	svc := state()
	if class(svc) == 1 {
		return svc, false
	}
	return svc, panel()
}

// Wait for an old host without forcibly killing it: cleanup can take
// longer than expected, and terminating it interrupts active traffic.
func waitHostExit(ctx context.Context, pid int, alive func(int) bool, interval time.Duration) error {
	if pid <= 0 {
		return fmt.Errorf("не задан корректный pid старого хоста")
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !alive(pid) {
			return nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
