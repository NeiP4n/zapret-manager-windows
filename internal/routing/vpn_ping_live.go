package routing

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"
)

// VPNPingLiveContext publishes each completed measurement independently.
// The bounded worker pool avoids flooding the controller on large subscriptions.
func VPNPingLiveContext(ctx context.Context) error {
	pingMu.Lock()
	if livePingCancel != nil {
		livePingCancel()
	}
	ctx, cancel := context.WithCancel(ctx)
	livePingCancel = cancel
	pingGeneration++
	generation := pingGeneration
	pingRes, pingAt = nil, 0
	pingMu.Unlock()
	defer func() {
		cancel()
		pingMu.Lock()
		if generation == pingGeneration {
			livePingCancel = nil
		}
		pingMu.Unlock()
	}()

	groups, err := groupsForPingContext(ctx)
	if err != nil {
		return err
	}
	found := false
	names := map[string]bool{}
	for _, g := range groups {
		if g.Name == vpnGroup {
			found = true
		}
		if g.Name == vpnAutoGroup {
			for _, n := range g.Nodes {
				if n.Name != "" {
					names[n.Name] = true
				}
			}
		}
	}
	if !found || len(names) == 0 {
		return fmt.Errorf("нет узлов VPN для проверки")
	}
	pingMu.Lock()
	if generation != pingGeneration {
		pingMu.Unlock()
		return fmt.Errorf("проверка заменена более новой")
	}
	pingRes = make(map[string]int, len(names))
	pingAt = time.Now().Unix()
	pingMu.Unlock()

	work := make(chan string)
	var wg sync.WaitGroup
	workers := len(names)
	if workers > 4 {
		workers = 4
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for name := range work {
				if ctx.Err() != nil {
					return
				}
				var result struct {
					Delay int `json:"delay"`
				}
				path := "/proxies/" + url.PathEscape(name) + "/delay?url=" + url.QueryEscape("https://www.gstatic.com/generate_204") + "&timeout=4000"
				err := doCtrl(ctx, 7*time.Second, "GET", path, nil, &result)
				delay := result.Delay
				if err != nil || delay < 0 {
					delay = 0
				}
				pingMu.Lock()
				if generation == pingGeneration && ctx.Err() == nil {
					pingRes[name] = delay
				}
				pingMu.Unlock()
			}
		}()
	}
send:
	for name := range names {
		select {
		case work <- name:
		case <-ctx.Done():
			break send
		}
	}
	close(work)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	pingMu.Lock()
	defer pingMu.Unlock()
	if generation != pingGeneration {
		return fmt.Errorf("проверка заменена более новой")
	}
	for _, delay := range pingRes {
		if delay > 0 {
			return nil
		}
	}
	return fmt.Errorf("ни один из %d узлов VPN не ответил", len(names))
}
