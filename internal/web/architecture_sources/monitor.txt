// Package monitor reports locally observed application sockets and estimated routes.
package monitor

import (
	"context"
	"net"
	"sync"
	"time"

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
	Route       string `json:"route"`
}

type Snapshot struct {
	Rows    []Row `json:"rows"`
	Loading bool  `json:"loading"`
	Updated int64 `json:"updated"`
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
		go refresh()
	}
	return state.snapshot
}

func refresh() {
	apps := osx.UserNetworkApps()
	rows := make([]Row, 0, len(apps))
	for _, a := range apps {
		address := ""
		if len(a.Addresses) > 0 {
			address = a.Addresses[0]
		}
		route := routing.ExplainRouteProg(address, a.Path).Route
		rows = append(rows, Row{Name: a.Name, Path: a.Path, Address: address, Connections: len(a.Addresses), UDP: a.UDP, Route: route})
	}
	// Probe only observed TCP peers. ICMP may be blocked and does not measure
	// an application's own protocol or guarantee the same route.
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				if ctx.Err() != nil {
					continue
				}
				probeCtx, stop := context.WithTimeout(ctx, 1200*time.Millisecond)
				ms, err := osx.PingHost(probeCtx, rows[index].Address)
				stop()
				if err == nil {
					rows[index].Ping = &ms
				}
			}
		}()
	}
	seen := map[string]bool{}
send:
	for i := range rows {
		addr := rows[i].Address
		if net.ParseIP(addr) == nil || net.ParseIP(addr).IsLoopback() || net.ParseIP(addr).IsLinkLocalUnicast() || seen[addr] {
			continue
		}
		seen[addr] = true
		select {
		case jobs <- i:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	// Share the same measurement between apps connected to the same peer.
	measured := map[string]*int{}
	for i := range rows {
		if rows[i].Ping != nil {
			measured[rows[i].Address] = rows[i].Ping
		}
	}
	for i := range rows {
		if p := measured[rows[i].Address]; p != nil {
			rows[i].Ping = p
		}
	}
	state.Lock()
	state.snapshot = Snapshot{Rows: rows, Updated: time.Now().Unix()}
	state.at = time.Now()
	state.Unlock()
}
