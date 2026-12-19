package doh

// Failover — the router's doh_watch/_doh_fo_* ported: a preferred server plus a chain of
// up to three backups, per-server backoff marks, an events journal, a "direct" parking
// mode on plain DNS, and clock-skew awareness. Watch() runs it about once a minute.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

type FOEvent struct {
	At   int64  `json:"at"`
	Text string `json:"text"`
}

type badMark struct {
	At int64 `json:"at"`
	N  int   `json:"n"`
}

// foState is the runtime failover state (router: DOH_FO_STATE + DOH_FO_EVENTS).
type foState struct {
	Active   string             `json:"active,omitempty"`
	Mode     string             `json:"mode,omitempty"` // normal | backup | direct
	Fails    int                `json:"fails"`
	Okc      int                `json:"okc"`
	Since    int64              `json:"since"`
	LFail    int                `json:"lfail"`
	ClockBad bool               `json:"clock_bad"`
	Bad      map[string]badMark `json:"bad,omitempty"`
	Events   []FOEvent          `json:"events,omitempty"`
}

var kvFO = app.NewKV("doh_fo")

func loadState() foState {
	st := foState{Mode: "normal"}
	kvFO.Load(&st)
	if st.Mode == "" {
		st.Mode = "normal"
	}
	return st
}

func saveState(st foState) { _ = kvFO.Save(&st) }

func clearState() { saveState(foState{Mode: "normal"}) }

func (st *foState) eventAt(now time.Time, text string) {
	app.Logf("doh: %s", text)
	st.Events = append(st.Events, FOEvent{At: now.Unix(), Text: text})
	if len(st.Events) > 10 {
		st.Events = st.Events[len(st.Events)-10:]
	}
}

// foEvent records an event outside the watch (enable/switch/failsafe paths).
func foEvent(text string) {
	st := loadState()
	st.eventAt(time.Now(), text)
	saveState(st)
}

type FailoverInfo struct {
	FO         bool      `json:"fo"`
	Direct     bool      `json:"direct"`
	Pref       string    `json:"pref"`
	PrefName   string    `json:"pref_name"`
	Active     string    `json:"active"`
	ActiveName string    `json:"active_name"`
	Chain      []string  `json:"chain"`
	Mode       string    `json:"mode"`
	Since      int64     `json:"since"`
	Fails      int       `json:"fails"`
	Events     []FOEvent `json:"events"`
}

func failoverInfo(c Config) FailoverInfo {
	st := loadState()
	active := st.Active
	if active == "" {
		active = c.Provider
	}
	chain := c.Chain
	if chain == nil {
		chain = []string{}
	}
	events := st.Events
	if events == nil {
		events = []FOEvent{}
	}
	return FailoverInfo{FO: c.Failover, Direct: c.Direct, Pref: c.Provider, PrefName: c.nameOfRef(c.Provider),
		Active: active, ActiveName: c.nameOfRef(active), Chain: chain, Mode: st.Mode,
		Since: st.Since, Fails: st.Fails, Events: events}
}

// ---------------- backoff (router: _doh_bad_wait/_skip/_mark/_clear) ----------------

// badWaitN: 10 minutes, doubling per mark, capped at 2 hours.
func badWaitN(n int) time.Duration {
	w := 600 * time.Second
	for n > 1 && w < 7200*time.Second {
		w *= 2
		n--
	}
	if w > 7200*time.Second {
		w = 7200 * time.Second
	}
	return w
}

func badSkipAt(st foState, ref string, now time.Time) bool {
	m, ok := st.Bad[ref]
	if !ok || m.At == 0 {
		return false
	}
	return now.Unix()-m.At < int64(badWaitN(m.N).Seconds())
}

func badMarkAt(st *foState, ref string, now time.Time) {
	if st.Bad == nil {
		st.Bad = map[string]badMark{}
	}
	m := st.Bad[ref]
	m.At, m.N = now.Unix(), m.N+1
	st.Bad[ref] = m
}

func badClear(st *foState, ref string) { delete(st.Bad, ref) }

func badWaitMin(st foState, ref string) int {
	m := st.Bad[ref]
	return int(badWaitN(m.N) / time.Minute)
}

// foCandidates orders switch candidates: the preferred server first (when not current),
// then the chain without the preferred and the current (router: pref + _doh_fo_pool).
func foCandidates(pref, cur string, chain []string) []string {
	var out []string
	if pref != "" && pref != cur {
		out = append(out, pref)
	}
	for _, id := range chain {
		if id != pref && id != cur {
			out = append(out, id)
		}
	}
	return out
}

func modeFor(cand, pref string) string {
	if cand == pref {
		return "normal"
	}
	return "backup"
}

// ---------------- probes ----------------

// probeServer asks a DoH server directly (through bootstrap, never through the local
// proxy) and checks the answer is real — the port of the router's _doh_probe verdict:
// reachable, answers, and not a sink (0.0.0.0/127.x only).
func probeServer(ref string) bool {
	c := load()
	u := urlOfRef(ref)
	if u == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	ips, err := Query(ctx, u, "example.com", c.bootstrapFor(ref))
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if ip != "0.0.0.0" && !strings.HasPrefix(ip, "127.") {
			return true
		}
	}
	return false
}

func proxyAddr() string {
	if app.Dev {
		return "127.0.0.1:5353"
	}
	return "127.0.0.1:53"
}

// localLive asks the local proxy for a unique label (cache-proof, router: _doh_live_real):
// a Success or NXDOMAIN answer proves the whole chain — proxy and upstream — works;
// SERVFAIL or silence means it does not.
func localLive() bool {
	name := fmt.Sprintf("zm%08d.example.com", time.Now().UnixNano()%100000000)
	dn, err := dnsmessage.NewName(name + ".")
	if err != nil {
		return false
	}
	id := uint16(time.Now().UnixNano())
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: id, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: dn, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	wire, err := m.Pack()
	if err != nil {
		return false
	}
	conn, err := net.DialTimeout("udp", proxyAddr(), 3*time.Second)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write(wire); err != nil {
		return false
	}
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return false
	}
	var p dnsmessage.Parser
	h, err := p.Start(buf[:n])
	if err != nil || h.ID != id || !h.Response {
		return false
	}
	return h.RCode == dnsmessage.RCodeSuccess || h.RCode == dnsmessage.RCodeNameError
}

func localLiveWait(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if localLiveFn() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Second)
	}
}

// Seams for tests (the watch's outside world).
var (
	probeFn     = probeServer
	localLiveFn = localLive
	clockBadFn  = clockBad
	reapplyFn   = reapplyAdapters
	foSleep     = time.Sleep
	proxyUpFn   = func() bool {
		mu.Lock()
		defer mu.Unlock()
		return proxy != nil
	}
	applyFn = func(ref string) bool {
		mu.Lock()
		defer mu.Unlock()
		c := load()
		ok := applyCheckedLocked(&c, ref)
		if ok {
			applyForce(c)
		}
		save(c)
		return ok
	}
	directFn = func() {
		mu.Lock()
		defer mu.Unlock()
		c := load()
		if proxy != nil {
			proxy.Stop()
			proxy = nil
		}
		restoreSystem(&c)
		osx.FirewallRemove(fwForceU)
		osx.FirewallRemove(fwForceT)
		save(c)
	}
)

// ---------------- clock skew ----------------

var (
	clockMu    sync.Mutex
	clockCache struct {
		at        time.Time
		skew      time.Duration
		known     bool
		measuring bool
	}
)

// ClockSkew returns the measured offset of the local clock against HTTPS Date headers
// (cached, refreshed in the background — status calls never block on it).
func ClockSkew() (time.Duration, bool) {
	clockMu.Lock()
	known, skew := clockCache.known, clockCache.skew
	if time.Since(clockCache.at) > 10*time.Minute && !clockCache.measuring {
		clockCache.measuring = true
		go measureClock()
	}
	clockMu.Unlock()
	return skew, known
}

func measureClock() {
	var skew time.Duration
	var ok bool
	for _, u := range []string{"https://cloudflare-dns.com/dns-query", "https://dns.google/dns-query"} {
		if skew, ok = httpDateSkew(u); ok {
			break
		}
	}
	clockMu.Lock()
	clockCache.measuring = false
	if ok {
		clockCache.at, clockCache.skew, clockCache.known = time.Now(), skew, true
	} else {
		clockCache.at = time.Now() // do not hammer when offline; keep the old value
	}
	clockMu.Unlock()
}

func httpDateSkew(u string) (time.Duration, bool) {
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: nil}}
	req, err := http.NewRequest("HEAD", u, nil)
	if err != nil {
		return 0, false
	}
	t0 := time.Now()
	resp, err := client.Do(req)
	t1 := time.Now()
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	srv, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return 0, false
	}
	return srv.Sub(t0.Add(t1.Sub(t0) / 2)), true
}

// clockBad mirrors the router's _zm_clock_ok plus a real skew check: a year before 2025
// (clock never synced) or a measured offset over two minutes — TLS checks fail then,
// and with them every DoH probe.
func clockBad() bool {
	if time.Now().Year() < 2025 {
		return true
	}
	if skew, known := ClockSkew(); known && (skew > 2*time.Minute || skew < -2*time.Minute) {
		return true
	}
	return false
}

// ---------------- the watch (router: doh_watch) ----------------

var foMu sync.Mutex

func watchFailover() {
	if !foMu.TryLock() {
		return // a previous round is still running (router: lock dir)
	}
	defer foMu.Unlock()
	watchFailoverAt(time.Now())
}

func watchFailoverAt(now time.Time) {
	c := load()
	st := loadState()
	defer func() { saveState(st) }()
	pref := c.Provider
	cur := st.Active
	if cur == "" || !validRef(cur) {
		cur = pref
	}
	if st.Mode != "direct" {
		reapplyFn() // adapters that appeared later get pointed at the proxy
	}

	// Clock first (router): with a wrong clock no probe can be trusted.
	if clockBadFn() {
		if !st.ClockBad {
			st.ClockBad = true
			st.eventAt(now, fmt.Sprintf("часы компьютера показывают %s — без верного времени DoH-серверы не проверить, автопереключение ждёт синхронизации времени", now.Format("02.01.2006")))
		}
		if st.Mode != "direct" && c.Direct && !localLiveFn() && !localLiveFn() {
			directFn()
			st.Mode, st.Fails, st.Okc, st.Since = "direct", 0, 0, now.Unix()
			st.eventAt(now, "из-за неверного времени DNS через DoH не работает — временно идёт через обычные серверы, вернёмся на DoH после синхронизации времени")
		}
		return
	}
	if st.ClockBad {
		st.ClockBad = false
		st.eventAt(now, "время синхронизировано — автопереключение DoH снова следит за серверами")
	}

	// Parked on plain DNS: take the first server that answers again.
	if st.Mode == "direct" {
		for _, cand := range foCandidates(pref, "", c.Chain) {
			if badSkipAt(st, cand, now) {
				continue
			}
			if !probeFn(cand) {
				continue
			}
			if !applyFn(cand) {
				badMarkAt(&st, cand, now)
				continue
			}
			badClear(&st, cand)
			st.Active, st.Mode = cand, modeFor(cand, pref)
			st.Fails, st.Okc, st.Since = 0, 0, now.Unix()
			st.eventAt(now, fmt.Sprintf("%s отвечает — DNS снова идёт через DoH", c.nameOfRef(cand)))
			break
		}
		return
	}

	// The proxy died on its own — restart it on the current server.
	proxyDown := !proxyUpFn()
	if proxyDown {
		if applyFn(cur) {
			st.Fails, st.LFail = 0, 0
			st.eventAt(now, fmt.Sprintf("прокси DoH остановился — запустили его снова, DNS идёт через %s", c.nameOfRef(cur)))
			return
		}
		// A failed local restart is a failed health check, even if the
		// upstream answers independently. Let the normal fallback run.
		st.Okc = 0
	}

	// Return to the preferred server once it answers steadily (router: okc >= 2).
	if !proxyDown && cur != pref && c.Failover && !badSkipAt(st, pref, now) {
		if probeFn(pref) {
			st.Okc++
		} else {
			st.Okc = 0
		}
		if st.Okc >= 2 {
			if applyFn(pref) {
				st.Active, st.Mode = pref, "normal"
				st.Fails, st.Okc, st.Since = 0, 0, now.Unix()
				st.eventAt(now, fmt.Sprintf("%s снова отвечает — вернулись на него с %s", c.nameOfRef(pref), c.nameOfRef(cur)))
				return
			}
			badMarkAt(&st, pref, now)
			st.Okc = 0
			st.eventAt(now, fmt.Sprintf("%s отвечает, но DNS через него не заработал — остаёмся на %s, снова попробуем через %d мин", c.nameOfRef(pref), c.nameOfRef(cur), badWaitMin(st, pref)))
		}
	}

	if !proxyDown && curAlive(c, &st, cur) {
		st.Fails = 0
		if cur == pref && st.Since > 0 && now.Unix()-st.Since >= 3600 {
			badClear(&st, pref)
		}
		return
	}
	st.Fails++
	if st.Fails < 2 {
		return
	}
	flap := cur == pref && st.Since > 0 && now.Unix()-st.Since < 1800
	if c.Failover {
		for _, cand := range foCandidates(pref, cur, c.Chain) {
			if badSkipAt(st, cand, now) {
				continue
			}
			if !probeFn(cand) {
				continue
			}
			if !applyFn(cand) {
				badMarkAt(&st, cand, now)
				continue
			}
			badClear(&st, cand)
			st.Active, st.Mode = cand, modeFor(cand, pref)
			st.Fails, st.Okc, st.Since = 0, 0, now.Unix()
			if flap {
				badMarkAt(&st, pref, now)
				st.eventAt(now, fmt.Sprintf("%s снова перестал отвечать вскоре после возврата — DNS переключён на %s, к %s вернёмся не раньше чем через %d мин", c.nameOfRef(cur), c.nameOfRef(cand), c.nameOfRef(pref), badWaitMin(st, pref)))
			} else {
				st.eventAt(now, fmt.Sprintf("%s не отвечает — DNS переключён на %s", c.nameOfRef(cur), c.nameOfRef(cand)))
			}
			return
		}
	}
	if c.Direct {
		directFn()
		st.Mode, st.Fails, st.Okc, st.Since = "direct", 0, 0, now.Unix()
		st.eventAt(now, "не отвечает ни один сервер — DNS временно идёт без DoH, через обычные серверы")
	} else if st.Fails == 2 {
		st.eventAt(now, fmt.Sprintf("%s не отвечает, запасные из цепочки тоже — DoH не выключаем, ждём, когда какой-нибудь ответит", c.nameOfRef(cur)))
	}
}

// curAlive mirrors _doh_cur_alive: the local chain is checked twice; when the server
// itself answers but local DNS hangs, the proxy is restarted (marks 1 and 3); only the
// third strike counts the server as dead.
func curAlive(c Config, st *foState, cur string) bool {
	if localLiveFn() {
		st.LFail = 0
		return true
	}
	foSleep(2 * time.Second)
	if localLiveFn() {
		st.LFail = 0
		return true
	}
	if !probeFn(cur) {
		return false
	}
	st.LFail++
	if st.LFail == 1 || st.LFail == 3 {
		if applyFn(cur) {
			st.LFail = 0
			st.eventAt(time.Now(), fmt.Sprintf("%s отвечает, а DNS на компьютере завис — перезапустили прокси DoH", c.nameOfRef(cur)))
			return true
		}
	}
	return st.LFail < 3
}
