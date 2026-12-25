package awg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"
)

type warpFile struct {
	exists bool
	data   []byte
}
type warpTrialOps struct {
	state     func() (string, error)
	write     func(warpFile) error
	read      func() (warpFile, error)
	start     func(context.Context) error
	stop      func(context.Context) error
	handshake func(context.Context) (int64, error)
	pause     func(context.Context) error
	now       func() time.Time
	say       func(string, ...any)
	preserve  func(warpFile) (func(bool) error, error)
}

func sameWarpFile(a, b warpFile) bool { return a.exists == b.exists && bytes.Equal(a.data, b.data) }

func checkWarpState(ops warpTrialOps, want string) error {
	state, err := ops.state()
	if err != nil {
		return fmt.Errorf("чтение состояния службы: %w", err)
	}
	if state != want {
		return fmt.Errorf("ожидалось состояние %s, получено %s", want, state)
	}
	return nil
}

// Restore bytes even if service cleanup fails. Never restart on unverified
// cleanup or failed file restoration, and never describe partial rollback as
// success. The cancelled operation's context is deliberately not reused.
func rollbackWarpTrial(original warpFile, originalState string, changed bool, ops warpTrialOps) error {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	var errs []error
	state, err := ops.state()
	if err != nil {
		errs = append(errs, fmt.Errorf("чтение состояния при откате: %w", err))
	}
	// If pre-write cleanup failed without changing the prior service or file,
	// no further stop/start is needed.
	if !changed && err == nil && state == originalState {
		current, e := ops.read()
		if e == nil && sameWarpFile(current, original) {
			return nil
		}
	}
	clean := err == nil
	if clean && state != "absent" {
		if e := ops.stop(ctx); e != nil {
			errs = append(errs, fmt.Errorf("остановка при откате: %w", e))
		}
		if e := checkWarpState(ops, "absent"); e != nil {
			errs = append(errs, e)
			clean = false
		}
	}
	fileOK := true
	if e := ops.write(original); e != nil {
		errs = append(errs, fmt.Errorf("восстановление конфигурации: %w", e))
	}
	if current, e := ops.read(); e != nil {
		errs = append(errs, fmt.Errorf("чтение восстановленной конфигурации: %w", e))
		fileOK = false
	} else if !sameWarpFile(current, original) {
		errs = append(errs, fmt.Errorf("исходные байты конфигурации не подтверждены"))
		fileOK = false
	}
	if clean && fileOK && originalState == "running" {
		if e := ops.start(ctx); e != nil {
			errs = append(errs, fmt.Errorf("восстановление исходной службы: %w", e))
		}
		if e := checkWarpState(ops, "running"); e != nil {
			errs = append(errs, e)
		}
	} else if clean && originalState == "absent" {
		if e := checkWarpState(ops, "absent"); e != nil {
			errs = append(errs, e)
		}
	}
	return errors.Join(errs...)
}

// runWarpTrial only advances to another endpoint after a clean failed
// handshake probe. Every failed/cancelled mutation restores the original file
// and its observed running/absent state, or returns an explicit rollback error.
func runWarpTrial(ctx context.Context, original warpFile, endpoints []string, conf func(string) []byte, probe bool, ops warpTrialOps) (selected string, retErr error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(endpoints) == 0 {
		return "", fmt.Errorf("нет точек входа WARP")
	}
	current, err := ops.read()
	if err != nil {
		return "", fmt.Errorf("чтение исходной конфигурации: %w", err)
	}
	if !sameWarpFile(original, current) {
		return "", fmt.Errorf("конфигурация изменилась во время подготовки; повторите операцию")
	}
	state, err := ops.state()
	if err != nil {
		return "", fmt.Errorf("чтение состояния службы: %w", err)
	}
	if state != "running" && state != "absent" {
		return "", fmt.Errorf("служба в состоянии %s — безопасный автоподбор не начат", state)
	}
	if state == "running" && (!original.exists || len(original.data) == 0) {
		return "", fmt.Errorf("исходная конфигурация отсутствует; безопасный откат невозможен")
	}
	previous := int64(0)
	if probe && state == "running" {
		previous, err = ops.handshake(ctx)
		if err != nil {
			return "", fmt.Errorf("чтение предыдущего рукопожатия: %w", err)
		}
		if previous < 0 || previous > ops.now().Unix() {
			return "", fmt.Errorf("некорректное предыдущее рукопожатие")
		}
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	var preserveDone func(bool) error
	if ops.preserve != nil {
		preserveDone, err = ops.preserve(original)
		if err != nil {
			return "", fmt.Errorf("не удалось сохранить резервную конфигурацию: %w", err)
		}
	}
	mutated, changed, committed := false, false, false
	defer func() {
		keep := false
		if mutated && !committed {
			if e := rollbackWarpTrial(original, state, changed, ops); e != nil {
				keep = true
				retErr = errors.Join(retErr, fmt.Errorf("откат не подтверждён: %w", e))
			} else {
				ops.say("   исходная конфигурация и состояние восстановлены")
			}
		}
		if preserveDone != nil {
			if e := preserveDone(keep); e != nil {
				ops.say("   резервная копия не удалена: %v", e)
			}
		}
	}()
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if state == "running" {
		mutated = true
		if err = ops.stop(ctx); err != nil {
			return "", fmt.Errorf("остановка исходной службы: %w", err)
		}
		if err = checkWarpState(ops, "absent"); err != nil {
			return "", err
		}
	}
	for i, ep := range endpoints {
		if err = ctx.Err(); err != nil {
			return "", err
		}
		if err = checkWarpState(ops, "absent"); err != nil {
			return "", err
		}
		ops.say("==> [%d/%d] Точка входа %s", i+1, len(endpoints), ep)
		mutated, changed = true, true
		next := warpFile{true, conf(ep)}
		if err = ops.write(next); err != nil {
			return "", fmt.Errorf("сохранение конфигурации: %w", err)
		}
		if current, e := ops.read(); e != nil {
			return "", fmt.Errorf("чтение новой конфигурации: %w", e)
		} else if !sameWarpFile(current, next) {
			return "", fmt.Errorf("новая конфигурация не подтверждена")
		}
		if err = ctx.Err(); err != nil {
			return "", err
		}
		if probe || state == "running" {
			start := ops.now()
			if err = ops.start(ctx); err != nil {
				return "", fmt.Errorf("запуск службы: %w", err)
			}
			if err = checkWarpState(ops, "running"); err != nil {
				return "", err
			}
			if probe {
				fresh := false
				last := previous
				for poll := 0; poll < 10; poll++ {
					if err = ctx.Err(); err != nil {
						return "", err
					}
					if err = ops.pause(ctx); err != nil {
						return "", err
					}
					if err = ctx.Err(); err != nil {
						return "", err
					}
					hs, e := ops.handshake(ctx)
					if e != nil {
						return "", fmt.Errorf("чтение рукопожатия: %w", e)
					}
					if err = ctx.Err(); err != nil {
						return "", err
					}
					now := ops.now()
					if hs < 0 || hs > now.Unix() {
						return "", fmt.Errorf("некорректный timestamp рукопожатия")
					}
					if probeHandshakeFresh(hs, previous, start, now) {
						fresh = true
						break
					}
					if hs > last {
						last = hs
					}
				}
				if !fresh {
					previous = last
					if err = ctx.Err(); err != nil {
						return "", err
					}
					ops.say("   нет нового рукопожатия")
					if err = ops.stop(ctx); err != nil {
						return "", fmt.Errorf("остановка неудачной попытки: %w", err)
					}
					if err = checkWarpState(ops, "absent"); err != nil {
						return "", err
					}
					continue
				}
				if err = checkWarpState(ops, "running"); err != nil {
					return "", err
				}
			}
		}
		want := state
		if probe {
			want = "running"
		}
		if err = checkWarpState(ops, want); err != nil {
			return "", err
		}
		if current, e := ops.read(); e != nil {
			return "", fmt.Errorf("чтение итоговой конфигурации: %w", e)
		} else if !sameWarpFile(current, next) {
			return "", fmt.Errorf("итоговая конфигурация изменилась")
		}
		if err = ctx.Err(); err != nil {
			return "", err
		}
		committed = true
		return ep, nil
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("ни одна точка входа WARP не подтвердила новое рукопожатие")
}
