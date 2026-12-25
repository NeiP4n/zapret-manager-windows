package awg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

type fakeWarpTrial struct {
	file                                       warpFile
	state                                      string
	calls                                      []string
	readErr, errorStart, errorStop, errorWrite error
	handshakeValue                             int64
	pauseHook                                  func()
	startHook                                  func()
	startState                                 string
	writeHook                                  func(warpFile) error
	stateErr                                   error
	preserved, kept                            bool
}

func (f *fakeWarpTrial) ops() warpTrialOps {
	return warpTrialOps{state: func() (string, error) { return f.state, f.stateErr }, read: func() (warpFile, error) { return f.file, nil }, write: func(v warpFile) error {
		f.calls = append(f.calls, "write:"+string(v.data))
		if f.writeHook != nil {
			if err := f.writeHook(v); err != nil {
				return err
			}
		}
		if f.errorWrite != nil {
			return f.errorWrite
		}
		f.file = v
		return nil
	}, start: func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		f.calls = append(f.calls, "start")
		if f.startHook != nil {
			f.startHook()
		}
		if f.errorStart != nil {
			return f.errorStart
		}
		f.state = "running"
		if f.startState != "" {
			f.state = f.startState
		}
		return nil
	}, stop: func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		f.calls = append(f.calls, "stop")
		if f.errorStop != nil {
			return f.errorStop
		}
		f.state = "absent"
		return nil
	}, handshake: func(context.Context) (int64, error) { return f.handshakeValue, f.readErr }, pause: func(context.Context) error {
		if f.pauseHook != nil {
			f.pauseHook()
		}
		return nil
	}, now: func() time.Time { return time.Unix(1000, 0) }, say: func(string, ...any) {}, preserve: func(warpFile) (func(bool) error, error) {
		f.preserved = true
		return func(keep bool) error { f.kept = keep; return nil }, nil
	}}
}
func fakeWarpConf(ep string) []byte { return []byte(ep) }
func TestWarpTrialRollbackAllFailed(t *testing.T) {
	for _, state := range []string{"running", "absent"} {
		t.Run(state, func(t *testing.T) {
			old := warpFile{true, []byte("old\r\n")}
			f := &fakeWarpTrial{file: old, state: state}
			if _, err := runWarpTrial(context.Background(), old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops()); err == nil {
				t.Fatal("expected failure")
			}
			if !reflect.DeepEqual(f.file, old) || f.state != state {
				t.Fatalf("rollback did not restore original: file=%q state=%s calls=%v", f.file.data, f.state, f.calls)
			}
		})
	}
}
func TestWarpTrialCancelStopsEnumeration(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old := warpFile{true, []byte("old")}
	f := &fakeWarpTrial{file: old, state: "absent", pauseHook: cancel}
	_, err := runWarpTrial(ctx, old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error=%v calls=%v", err, f.calls)
	}
	if !reflect.DeepEqual(f.file, old) || f.state != "absent" {
		t.Fatal("cancel did not restore original")
	}
	for _, c := range f.calls {
		if c == "write:ep2" {
			t.Fatal("cancel tried another endpoint")
		}
	}
}
func TestWarpTrialMissingFileRollback(t *testing.T) {
	old := warpFile{}
	f := &fakeWarpTrial{file: old, state: "absent"}
	if _, err := runWarpTrial(context.Background(), old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops()); err == nil {
		t.Fatal("expected failure")
	}
	if f.file.exists {
		t.Fatal("failed probe left created file")
	}
}

func TestWarpTrialSuccessAndExplicitSave(t *testing.T) {
	old := warpFile{true, []byte("old")}
	for _, tc := range []struct {
		name, state string
		probe       bool
		wantState   string
	}{
		{"probe_absent", "absent", true, "running"}, {"probe_running", "running", true, "running"}, {"explicit_absent", "absent", false, "absent"}, {"explicit_running", "running", false, "running"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeWarpTrial{file: old, state: tc.state, handshakeValue: 900}
			f.pauseHook = func() { f.handshakeValue = 1000 }
			ep, err := runWarpTrial(context.Background(), old, []string{"ep1", "ep2"}, fakeWarpConf, tc.probe, f.ops())
			if err != nil || ep != "ep1" || f.state != tc.wantState || string(f.file.data) != "ep1" || f.kept {
				t.Fatalf("ep=%s err=%v state=%s file=%q kept=%v", ep, err, f.state, f.file.data, f.kept)
			}
		})
	}
}
func TestWarpTrialPreflight(t *testing.T) {
	old := warpFile{true, []byte("old")}
	for _, state := range []string{"stopped", "2", "unknown"} {
		t.Run(state, func(t *testing.T) {
			f := &fakeWarpTrial{file: old, state: state}
			if _, err := runWarpTrial(context.Background(), old, []string{"ep"}, fakeWarpConf, true, f.ops()); err == nil || len(f.calls) > 0 || f.preserved {
				t.Fatalf("unsafe preflight state=%s err=%v calls=%v", state, err, f.calls)
			}
		})
	}
	f := &fakeWarpTrial{file: old, state: "absent", stateErr: errors.New("SCM error")}
	if _, err := runWarpTrial(context.Background(), old, []string{"ep"}, fakeWarpConf, true, f.ops()); err == nil || len(f.calls) > 0 || f.preserved {
		t.Fatalf("SCM read failure mutated: %v %v", err, f.calls)
	}
	f = &fakeWarpTrial{file: warpFile{true, []byte("edited")}, state: "absent"}
	if _, err := runWarpTrial(context.Background(), old, []string{"ep"}, fakeWarpConf, true, f.ops()); err == nil || len(f.calls) > 0 || f.preserved {
		t.Fatal("concurrent edit accepted")
	}
}
func TestWarpTrialHandshakeReadError(t *testing.T) {
	old := warpFile{true, []byte("old")}
	for _, state := range []string{"running", "absent"} {
		t.Run(state, func(t *testing.T) {
			f := &fakeWarpTrial{file: old, state: state, readErr: errors.New("read error")}
			_, err := runWarpTrial(context.Background(), old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops())
			if err == nil || !strings.Contains(err.Error(), "рукопожатия") || !sameWarpFile(f.file, old) || f.state != state {
				t.Fatalf("err=%v state=%s calls=%v", err, f.state, f.calls)
			}
			for _, c := range f.calls {
				if c == "write:ep2" {
					t.Fatal("read error advanced endpoint")
				}
			}
			if state == "running" && len(f.calls) > 0 {
				t.Fatal("preflight read error stopped original")
			}
		})
	}
}
func TestWarpTrialRollbackFailureKeepsBackup(t *testing.T) {
	old := warpFile{true, []byte("old")}
	for _, mode := range []string{"stop", "write", "state"} {
		t.Run(mode, func(t *testing.T) {
			f := &fakeWarpTrial{file: old, state: "absent"}
			if mode == "stop" {
				f.errorStop = errors.New("stop failed")
			}
			if mode == "write" {
				f.writeHook = func(v warpFile) error {
					if sameWarpFile(v, old) {
						return errors.New("restore failed")
					}
					return nil
				}
			}
			if mode == "state" {
				f.pauseHook = func() { f.stateErr = errors.New("SCM unavailable") }
			}
			_, err := runWarpTrial(context.Background(), old, []string{"ep1"}, fakeWarpConf, true, f.ops())
			if err == nil || !strings.Contains(err.Error(), "откат не подтверждён") || !f.kept {
				t.Fatalf("rollback failure concealed: err=%v kept=%v calls=%v", err, f.kept, f.calls)
			}
			if mode != "write" && !sameWarpFile(f.file, old) {
				t.Fatal("file should be restored even though service cleanup failed")
			}
		})
	}
}
func TestWarpTrialCancellationBoundaries(t *testing.T) {
	old := warpFile{true, []byte("old")}
	for _, phase := range []string{"before", "write", "start", "preserve"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := &fakeWarpTrial{file: old, state: "absent"}
			if phase == "before" {
				cancel()
			}
			if phase == "write" {
				f.writeHook = func(v warpFile) error {
					if !sameWarpFile(v, old) {
						cancel()
					}
					return nil
				}
			}
			if phase == "start" {
				f.startHook = cancel
			}
			ops := f.ops()
			if phase == "preserve" {
				ops.preserve = func(warpFile) (func(bool) error, error) { cancel(); return func(bool) error { return nil }, nil }
			}
			_, err := runWarpTrial(ctx, old, []string{"ep1", "ep2"}, fakeWarpConf, true, ops)
			if !errors.Is(err, context.Canceled) || !sameWarpFile(f.file, old) || f.state != "absent" || f.kept {
				t.Fatalf("cancel: err=%v file=%q state=%s kept=%v calls=%v", err, f.file.data, f.state, f.kept, f.calls)
			}
			for _, c := range f.calls {
				if c == "write:ep2" {
					t.Fatal("cancel advanced")
				}
				if phase != "start" && c == "start" {
					t.Fatal("cancel started service")
				}
			}
		})
	}
}
func TestWarpTrialStartFailureRollsBack(t *testing.T) {
	old := warpFile{true, []byte("old")}
	f := &fakeWarpTrial{file: old, state: "absent", errorStart: errors.New("install exit error")}
	f.startHook = func() { f.state = "running" }
	_, err := runWarpTrial(context.Background(), old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops())
	if err == nil || !strings.Contains(err.Error(), "запуск службы") || !sameWarpFile(f.file, old) || f.state != "absent" || f.kept {
		t.Fatalf("err=%v state=%s file=%q calls=%v", err, f.state, f.file.data, f.calls)
	}
}
func TestWarpStrictHandshakeParser(t *testing.T) {
	for _, tc := range []struct {
		out  string
		want int64
		bad  bool
	}{{"peer\t0\r\n", 0, false}, {"peer\t1000\n", 1000, false}, {"", 0, true}, {"peer nope", 0, true}, {"different 1000", 0, true}, {"peer -1", 0, true}, {"peer 1\nother 2", 0, true}} {
		n, err := parseWarpHandshake(tc.out, "peer")
		if (err != nil) != tc.bad || n != tc.want {
			t.Fatalf("out=%q got %d,%v", tc.out, n, err)
		}
	}
}
func TestWarpPrivateFileAndBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "warp.conf")
	orig := warpFile{true, []byte("synthetic\r\n\x00")}
	if err := writeWarpFile(path, orig); err != nil {
		t.Fatal(err)
	}
	got, err := readWarpFile(path)
	if err != nil || !sameWarpFile(got, orig) {
		t.Fatal("bytes changed")
	}
	backup, err := privateWarpTemp(dir, ".warp-rollback-*.bak", orig.data)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(backup)
	if runtime.GOOS != "windows" {
		info, err := os.Stat(backup)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("backup permissions: %v %v", info, err)
		}
	}
	if strings.HasSuffix(backup, ".conf") {
		t.Fatal("backup enumerable as a tunnel")
	}
	if err = writeWarpFile(path, warpFile{}); err != nil {
		t.Fatal(err)
	}
	if got, err = readWarpFile(path); err != nil || got.exists {
		t.Fatal("missing file not restored")
	}
}
func TestWarpRegisterAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Register(ctx, func(string, ...any) {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}
func TestGenerateWarpExplicitDevEntry(t *testing.T) {
	oldBase, oldDev := app.Base, app.Dev
	app.Base, app.Dev = t.TempDir(), true
	app.ReloadSettings()
	t.Cleanup(func() { app.Base, app.Dev = oldBase, oldDev; app.ReloadSettings() })
	orig := warpFile{true, []byte(testWarpConf)}
	if err := writeWarpFile(WarpConf(), orig); err != nil {
		t.Fatal(err)
	}
	if err := app.RunJobSync("qa-warp-explicit", "QA WARP", func(j *app.Job) error { return GenerateWarp(j, WarpOpts{Endpoint: "192.0.2.1:1234", I1: "none"}) }, nil); err != nil {
		t.Fatal(err)
	}
	f, err := readWarpFile(WarpConf())
	if err != nil || !strings.Contains(string(f.data), "Endpoint = 192.0.2.1:1234") {
		t.Fatalf("wrong saved config: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(Dir(), ".warp-rollback-*.bak"))
	if err != nil || len(files) != 0 {
		t.Fatalf("backup left on success %v %v", files, err)
	}
}

func TestWarpTrialFreshnessAcrossAttempts(t *testing.T) {
	old := warpFile{true, []byte("old")}
	f := &fakeWarpTrial{file: old, state: "absent", handshakeValue: 900}
	poll := 0
	f.pauseHook = func() {
		poll++
		if poll > 10 {
			f.handshakeValue = 1000
		}
	}
	ep, err := runWarpTrial(context.Background(), old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops())
	if err != nil || ep != "ep2" || f.state != "running" || string(f.file.data) != "ep2" {
		t.Fatalf("fresh second attempt: %q %v %v", ep, err, f.calls)
	}
	f = &fakeWarpTrial{file: old, state: "absent", handshakeValue: 1001}
	if _, err = runWarpTrial(context.Background(), old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops()); err == nil || !strings.Contains(err.Error(), "timestamp") || !sameWarpFile(f.file, old) || f.state != "absent" {
		t.Fatalf("future timestamp: %v %v", err, f.calls)
	}
	for _, c := range f.calls {
		if c == "write:ep2" {
			t.Fatal("future timestamp was ignored")
		}
	}
}
func TestWarpTrialStartExitWithoutRunning(t *testing.T) {
	old := warpFile{true, []byte("old")}
	f := &fakeWarpTrial{file: old, state: "absent", startState: "absent"}
	_, err := runWarpTrial(context.Background(), old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops())
	if err == nil || !strings.Contains(err.Error(), "running") || !sameWarpFile(f.file, old) || f.state != "absent" {
		t.Fatalf("unverified service accepted: %v %v", err, f.calls)
	}
	for _, c := range f.calls {
		if c == "write:ep2" {
			t.Fatal("unconfirmed start advanced endpoint")
		}
	}
}
func TestWarpTrialRestoreStartFailure(t *testing.T) {
	old := warpFile{true, []byte("old")}
	f := &fakeWarpTrial{file: old, state: "running"}
	starts := 0
	f.startHook = func() {
		starts++
		if starts == 2 {
			f.errorStart = errors.New("restore start failed")
		}
	}
	_, err := runWarpTrial(context.Background(), old, []string{"ep1"}, fakeWarpConf, true, f.ops())
	if err == nil || !strings.Contains(err.Error(), "откат не подтверждён") || !sameWarpFile(f.file, old) || !f.kept {
		t.Fatalf("restore start: %v state=%s calls=%v", err, f.state, f.calls)
	}
}

func TestWarpTrialCancelRestoresRunningOriginal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old := warpFile{true, []byte("old\r\n")}
	f := &fakeWarpTrial{file: old, state: "running", handshakeValue: 900, pauseHook: cancel}
	_, err := runWarpTrial(ctx, old, []string{"ep1", "ep2"}, fakeWarpConf, true, f.ops())
	if !errors.Is(err, context.Canceled) || !sameWarpFile(f.file, old) || f.state != "running" || f.kept {
		t.Fatalf("cancelled running original: err=%v state=%s calls=%v", err, f.state, f.calls)
	}
	if !reflect.DeepEqual(f.calls, []string{"stop", "write:ep1", "start", "stop", "write:old\r\n", "start"}) {
		t.Fatalf("unexpected rollback order %v", f.calls)
	}
}
func TestWarpTrialBackupFailureNoMutation(t *testing.T) {
	old := warpFile{true, []byte("old")}
	f := &fakeWarpTrial{file: old, state: "running"}
	ops := f.ops()
	ops.preserve = func(warpFile) (func(bool) error, error) { return nil, errors.New("disk full") }
	if _, err := runWarpTrial(context.Background(), old, []string{"ep"}, fakeWarpConf, true, ops); err == nil || !strings.Contains(err.Error(), "резервную") || len(f.calls) > 0 || !sameWarpFile(f.file, old) || f.state != "running" {
		t.Fatalf("backup fail changed state: %v %v", err, f.calls)
	}
}
