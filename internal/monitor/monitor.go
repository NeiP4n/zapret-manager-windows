// Package monitor reports locally observed application sockets and estimated routes.
package monitor

import (
	"context"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/netmeasure"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/routing"
)

type Row struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Address     string `json:"address"`
	Connections int    `json:"addresses"`
	UDP         bool   `json:"udp"`
	Ping        *int   `json:"ping_ms"`
	PingState   string `json:"ping_state"`
	Route       string `json:"route"`
}

type Snapshot struct {
	Error   string `json:"error,omitempty"`
	Rows    []Row  `json:"rows"`
	Loading bool   `json:"loading"`
	Updated int64  `json:"updated"`
}

var state struct {
	sync.Mutex
	snapshot Snapshot
	at       time.Time
}

// Read starts at most one refresh, and only when a client requests the page.
// The cached result remains available while new probes are running.
func Read() Snapshot {
	state.Lock()
	defer state.Unlock()
	if !state.snapshot.Loading && time.Since(state.at) > 10*time.Second {
		state.snapshot.Loading = true
		go refresh(collectRows)
	}
	return state.snapshot
}

// A failed refresh must release the loading flag without replacing the last
// good sample. Throttle failures too so dashboard polling cannot spin.
func refresh(collect func() []Row) {
	defer func() {
		if recover() != nil {
			state.Lock()
			state.snapshot.Error = "Не удалось обновить список приложений"
			state.snapshot.Loading = false
			state.at = time.Now()
			state.Unlock()
		}
	}()
	rows := collect()
	now := time.Now()
	state.Lock()
	state.snapshot = Snapshot{Rows: rows, Updated: now.Unix()}
	state.at = now
	state.Unlock()
}

func collectRows() []Row {
	apps := osx.UserNetworkApps()
	plans := make([]netmeasure.Plan, len(apps))
	rows := make([]Row, len(apps))
	for i, a := range apps {
		plans[i] = netmeasure.Choose(a.Addresses, a.TCPRTT, a.UDP)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	type result struct {
		ms int
		ok bool
	}
	results := map[string]result{}
	var lock sync.Mutex
	jobs := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for addr := range jobs {
				if ctx.Err() != nil {
					continue
				}
				pctx, stop := context.WithTimeout(ctx, 1200*time.Millisecond)
				ms, err := osx.PingHost(pctx, addr)
				stop()
				lock.Lock()
				results[addr] = result{ms, err == nil && ms >= 0}
				lock.Unlock()
			}
		}()
	}
	// The first observed peer of every app gets priority before any second peer.
	// Keep the total and the deadline bounded; never probe placeholders.
	sent := map[string]bool{}
send:
	for candidate := 0; candidate < 2; candidate++ {
		for _, p := range plans {
			if len(p.Peers) <= candidate {
				continue
			}
			addr := p.Peers[candidate]
			if sent[addr] {
				continue
			}
			if len(sent) >= 48 {
				break send
			}
			select {
			case jobs <- addr:
				sent[addr] = true
			case <-ctx.Done():
				break send
			}
		}
	}
	close(jobs)
	wg.Wait()

	for i, a := range apps {
		p := plans[i]
		r := Row{Name: a.Name, Path: a.Path, Address: p.Address, Connections: len(a.Addresses), UDP: a.UDP, Ping: p.TCP, PingState: p.State}
		if len(p.Peers) > 0 {
			r.PingState = "not_sampled"
			for _, addr := range p.Peers {
				if v, tried := results[addr]; tried {
					r.PingState = "no_reply"
					if v.ok {
						ms := v.ms
						r.Address, r.Ping, r.PingState = addr, &ms, "icmp"
						break
					}
				}
			}
		}
		r.Route = routing.ExplainRouteProg(r.Address, a.Path).Route
		rows[i] = r
	}
	return rows
}
