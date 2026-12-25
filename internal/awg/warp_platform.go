package awg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

func readWarpFile(path string) (warpFile, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return warpFile{}, nil
	}
	if err != nil {
		return warpFile{}, err
	}
	if !info.Mode().IsRegular() {
		return warpFile{}, fmt.Errorf("конфигурация не является обычным файлом")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return warpFile{}, err
	}
	return warpFile{true, b}, nil
}

// WARP configuration and its temporary backup contain a private key. Use a
// private, non-.conf temp file (the tunnel inventory enumerates *.conf).
func privateWarpTemp(dir, pattern string, data []byte) (string, error) {
	policy, err := captureWarpACL("", false)
	if err != nil {
		return "", err
	}
	return privateWarpTempWithPolicy(dir, pattern, data, policy)
}

func privateWarpTempWithPolicy(dir, pattern string, data []byte, policy *warpACLPolicy) (out string, retErr error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := policy.create(dir, pattern)
	if err != nil {
		return "", err
	}
	path := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			if e := os.Remove(path); e != nil && !errors.Is(e, os.ErrNotExist) {
				retErr = errors.Join(retErr, fmt.Errorf("не удалось удалить временный файл WARP %s: %w", filepath.Base(path), e))
			}
		}
	}()
	if _, err = f.Write(data); err != nil {
		return "", err
	}
	if err = f.Sync(); err != nil {
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = policy.verify(path, true); err != nil {
		return "", err
	}
	ok = true
	return path, nil
}

func writeWarpFile(path string, file warpFile) error {
	current, err := readWarpFile(path)
	if err != nil {
		return err
	}
	policy, err := captureWarpACL(path, current.exists)
	if err != nil {
		return err
	}
	return writeWarpFileWithPolicy(path, file, policy)
}

func writeWarpFileWithPolicy(path string, file warpFile, policy *warpACLPolicy) error {
	// Never follow a symlink or remove a directory by treating it as config.
	current, err := readWarpFile(path)
	if err != nil {
		return err
	}
	if current.exists {
		if err = policy.verify(path, false); err != nil {
			return err
		}
	}
	if !file.exists {
		if err = os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	temp, err := privateWarpTempWithPolicy(filepath.Dir(path), ".warp-write-*.tmp", file.data, policy)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	// Same-directory atomic replace retains the protected source-file DACL.
	// Verify the exact destination policy as well, never report success on mismatch.
	if err = os.Rename(temp, path); err != nil {
		return err
	}
	return policy.verify(path, true)
}

func validWarpConf(b []byte) bool {
	conf := string(b)
	return strings.Contains(conf, "[Interface]") && strings.Contains(conf, "[Peer]") && field(conf, "PrivateKey") != "" && field(conf, "PublicKey") != ""
}

func parseWarpHandshake(out, peer string) (int64, error) {
	f := strings.Fields(out)
	if peer == "" || len(f) != 2 || f[0] != peer {
		return 0, fmt.Errorf("неожиданный ответ latest-handshakes или неверный peer")
	}
	n, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("некорректный timestamp latest-handshakes")
	}
	return n, nil // zero is a valid observation, not an error.
}

func readWarpHandshake(ctx context.Context) (int64, error) {
	exe := awgExe()
	if exe == "" {
		return 0, fmt.Errorf("awg.exe не найден")
	}
	current, err := readWarpFile(WarpConf())
	if err != nil {
		return 0, err
	}
	if !current.exists {
		return 0, fmt.Errorf("конфигурация отсутствует")
	}
	out, err := osx.Run(ctx, 10*time.Second, exe, "show", WarpName, "latest-handshakes")
	if err != nil {
		return 0, err
	}
	return parseWarpHandshake(out, field(string(current.data), "PublicKey"))
}

func waitWarpService(ctx context.Context, state func() (string, error), want string) error {
	check, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		if err := check.Err(); err != nil {
			return err
		}
		actual, err := state()
		if err != nil {
			return err
		}
		if err := check.Err(); err != nil {
			return err
		}
		if actual == want {
			return nil
		}
		t := time.NewTimer(250 * time.Millisecond)
		select {
		case <-check.Done():
			t.Stop()
			return fmt.Errorf("служба не достигла %s (%s): %w", want, actual, check.Err())
		case <-t.C:
		}
	}
}

func warpTrialBackend(original warpFile, say func(string, ...any)) (warpTrialOps, error) {
	confPath := WarpConf()
	policy, err := captureWarpACL(confPath, original.exists)
	if err != nil {
		return warpTrialOps{}, err
	}
	exe := clientExe()
	ops := warpTrialOps{read: func() (warpFile, error) {
		f, e := readWarpFile(confPath)
		if e != nil {
			return f, e
		}
		if f.exists {
			e = policy.verify(confPath, false)
		}
		return f, e
	}, write: func(f warpFile) error { return writeWarpFileWithPolicy(confPath, f, policy) }, now: time.Now, say: say,
		pause: func(ctx context.Context) error {
			timer := time.NewTimer(time.Second)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		},
		preserve: func(f warpFile) (func(bool) error, error) {
			if !f.exists {
				return nil, nil
			}
			path, err := privateWarpTempWithPolicy(filepath.Dir(confPath), ".warp-rollback-*.bak", f.data, policy)
			if err != nil {
				return nil, err
			}
			return func(keep bool) error {
				if keep {
					say("   резервная конфигурация сохранена локально: %s", filepath.Base(path))
					return nil
				}
				return os.Remove(path)
			}, nil
		},
	}
	if app.Dev || runtime.GOOS != "windows" {
		ops.state = func() (string, error) { return "absent", nil }
		ops.start = func(context.Context) error {
			return fmt.Errorf("запуск службы недоступен в dev")
		}
		ops.stop = func(context.Context) error { return nil }
		ops.handshake = func(context.Context) (int64, error) { return 0, fmt.Errorf("нет локальной службы") }
		return ops, nil
	}
	ops.state = func() (string, error) { return osx.ServiceStateChecked(serviceName(WarpName)) }
	ops.start = func(ctx context.Context) error {
		if app.S().DirectAll {
			return app.ErrDirectAll
		}
		if exe == "" {
			return fmt.Errorf("AmneziaWG не установлен")
		}
		statusHandshakes.forget(WarpName)
		defer statusHandshakes.forget(WarpName)
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := osx.Run(ctx, 60*time.Second, exe, "/installtunnelservice", confPath)
		if err != nil {
			return err
		}
		return waitWarpService(ctx, ops.state, "running")
	}
	ops.stop = func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		state, err := ops.state()
		if err != nil {
			return err
		}
		if state == "absent" {
			return nil
		}
		if exe == "" {
			return fmt.Errorf("AmneziaWG не установлен")
		}
		statusHandshakes.forget(WarpName)
		defer statusHandshakes.forget(WarpName)
		if err = ctx.Err(); err != nil {
			return err
		}
		_, err = osx.Run(ctx, 60*time.Second, exe, "/uninstalltunnelservice", WarpName)
		if err != nil {
			return err
		}
		return waitWarpService(ctx, ops.state, "absent")
	}
	ops.handshake = readWarpHandshake
	return ops, nil
}
