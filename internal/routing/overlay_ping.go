package routing

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

var overlayDelayCache struct {
	sync.Mutex
	key     string
	value   int
	checked time.Time
	busy    bool
}

// OverlayVPNDelay reports the selected node's last controller measurement.
// Refresh runs outside the control pipe, with a bounded timeout.
func OverlayVPNDelay() int {
	c := Load()
	if !c.VPN.Enabled || c.Mixomo.Enabled || c.TrafficMode == TrafficModeDirect || app.S().DirectAll || !osx.ProcRunning(procName) {
		return 0
	}
	key := c.VPN.ActiveSub + "\x00" + c.VPN.ActiveName + "\x00" + fmt.Sprint(c.CtrlPort)
	overlayDelayCache.Lock()
	defer overlayDelayCache.Unlock()
	if overlayDelayCache.key != key {
		overlayDelayCache.key = key
		overlayDelayCache.value = 0
		overlayDelayCache.checked = time.Time{}
	}
	value := overlayDelayCache.value
	if time.Since(overlayDelayCache.checked) > 12*time.Second {
		value = 0
	}
	if !overlayDelayCache.busy && time.Since(overlayDelayCache.checked) > 5*time.Second {
		overlayDelayCache.busy = true
		overlayDelayCache.checked = time.Now()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			delay := overlayVPNNodeDelay(ctx)
			overlayDelayCache.Lock()
			defer overlayDelayCache.Unlock()
			overlayDelayCache.busy = false
			if overlayDelayCache.key == key {
				overlayDelayCache.value = delay
			}
		}()
	}
	return value
}

func overlayVPNNodeDelay(ctx context.Context) int {
	type proxy struct {
		Now     string `json:"now"`
		Alive   *bool  `json:"alive"`
		History []struct {
			Delay int    `json:"delay"`
			Time  string `json:"time"`
		} `json:"history"`
	}
	get := func(name string) (proxy, bool) {
		var p proxy
		if name == "" {
			return p, false
		}
		err := doCtrl(ctx, 1500*time.Millisecond, "GET", "/proxies/"+url.PathEscape(name), nil, &p)
		return p, err == nil
	}
	group, ok := get(vpnGroup)
	if !ok {
		return 0
	}
	name := group.Now
	if name == vpnAutoGroup {
		auto, ok := get(vpnAutoGroup)
		if !ok {
			return 0
		}
		name = auto.Now
	}
	node, ok := get(name)
	if !ok || node.Alive == nil || !*node.Alive || len(node.History) == 0 {
		return 0
	}
	last := node.History[len(node.History)-1]
	stamp, err := time.Parse(time.RFC3339Nano, last.Time)
	if err != nil || time.Since(stamp) > 10*time.Minute || time.Until(stamp) > time.Minute {
		return 0
	}
	delay := last.Delay
	if delay < 0 {
		return 0
	}
	return delay
}
