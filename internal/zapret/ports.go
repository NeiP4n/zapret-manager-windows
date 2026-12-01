package zapret

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------------- ports from the strategy (router: _zp_* in backend.sh) ----------------
//
// On the router the NFQWS_PORTS_TCP/UDP options are reconciled with the strategy
// at every zapret_restart (_zp_sync): the effective port set is the union of the
// ports the current strategy's --filter-tcp/--filter-udp profiles name and the
// user's own ports (zapret.ports.own — whatever the effective ports hold that
// the strategy does not explain; captured once, then kept verbatim). A manual
// mode (zapret.ports.manual flag) turns the reconciliation off, and a strategy
// test (strategy_test.backup present) suspends it. Settings.PortsTCP/UDP play
// the role of the NFQWS_PORTS_* options here, PortsManual/PortsOwn* mirror the
// two state files. All comparisons are set-based (zp_norm), like the router's:
// token order in the stored string survives until a sync actually has to
// rewrite the set, which it does in canonical sorted form.

const (
	defPortsTCP = "80,443" // ZP_DEF_TCP
	defPortsUDP = "443"    // ZP_DEF_UDP
	maxPortRecs = 300      // ZP_MAX
)

// portRange is one interval of ports (zp_parse's lo/hi pair).
type portRange struct{ lo, hi int }

// portTokenShape classifies one list token: shape 0 = not a port, 1 = single
// port, 2 = range. Only digits (and one dash) are accepted, like the router's
// regexes; the numbers themselves are range-checked by the callers.
func portTokenShape(tok string) (a, b, shape int) {
	isNum := func(x string) bool {
		if x == "" {
			return false
		}
		for _, c := range x {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	}
	if i := strings.IndexByte(tok, '-'); i >= 0 {
		if !isNum(tok[:i]) || !isNum(tok[i+1:]) {
			return 0, 0, 0
		}
		a, _ = strconv.Atoi(tok[:i])
		b, _ = strconv.Atoi(tok[i+1:])
		return a, b, 2
	}
	if !isNum(tok) {
		return 0, 0, 0
	}
	a, _ = strconv.Atoi(tok)
	return a, a, 1
}

// parsePortIntervals parses a port list into sorted, merged intervals
// (zp_parse): whitespace is stripped, invalid tokens are skipped, bounds are
// 1..65535, overlapping and adjacent intervals merge.
func parsePortIntervals(s string) []portRange {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
	var rs []portRange
	for _, tok := range strings.Split(s, ",") {
		if tok == "" {
			continue
		}
		a, b, shape := portTokenShape(tok)
		if shape == 0 || a < 1 || b > 65535 || a > b {
			continue
		}
		rs = append(rs, portRange{a, b})
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].lo < rs[j].lo })
	out := rs[:0]
	for _, r := range rs {
		if n := len(out); n > 0 && r.lo <= out[n-1].hi+1 {
			if r.hi > out[n-1].hi {
				out[n-1].hi = r.hi
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

func formatPortIntervals(rs []portRange) string {
	parts := make([]string, len(rs))
	for i, r := range rs {
		if r.lo == r.hi {
			parts[i] = strconv.Itoa(r.lo)
		} else {
			parts[i] = strconv.Itoa(r.lo) + "-" + strconv.Itoa(r.hi)
		}
	}
	return strings.Join(parts, ",")
}

// normPorts canonicalizes a port list (zp_norm): sorted, merged intervals.
func normPorts(s string) string { return formatPortIntervals(parsePortIntervals(s)) }

// unionPorts is _zp_calc's union mode: the normalized union of two lists.
func unionPorts(a, b string) string {
	switch {
	case a == "":
		return normPorts(b)
	case b == "":
		return normPorts(a)
	default:
		return normPorts(a + "," + b)
	}
}

// diffPorts is zp_diff: the normalized part of a that b does not cover.
func diffPorts(a, b string) string {
	as, bs := parsePortIntervals(a), parsePortIntervals(b)
	var out []portRange
	for _, iv := range as {
		c := iv.lo
		for _, bv := range bs {
			if bv.hi < c {
				continue
			}
			if bv.lo > iv.hi {
				break
			}
			if bv.lo > c {
				out = append(out, portRange{c, bv.lo - 1})
			}
			if c = bv.hi + 1; c > iv.hi {
				break
			}
		}
		if c <= iv.hi {
			out = append(out, portRange{c, iv.hi})
		}
	}
	return formatPortIntervals(out)
}

// cleanPorts validates user-entered ports the way _zp_clean does: whitespace
// and semicolons act as separators, every token must be a port or a range,
// duplicates collapse, entry order is preserved (no sorting or merging).
// Errors carry the router's Russian texts.
func cleanPorts(s string) (string, error) {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == ';' {
			return ','
		}
		return r
	}, s)
	seen := map[string]bool{}
	var out []string
	for _, tok := range strings.Split(s, ",") {
		if tok == "" {
			continue
		}
		a, b, shape := portTokenShape(tok)
		switch {
		case shape == 0:
			return "", fmt.Errorf("«%s» — это не порт: нужно число или диапазон через дефис, например 443 или 50000-50100", tok)
		case a < 1 || a > 65535 || b < 1 || b > 65535:
			return "", fmt.Errorf("«%s» — порт должен быть от 1 до 65535", tok)
		case a > b:
			return "", fmt.Errorf("«%s» — в диапазоне первое число должно быть меньше второго", tok)
		}
		canon := strconv.Itoa(a)
		if a != b {
			canon += "-" + strconv.Itoa(b)
		}
		if seen[canon] {
			continue
		}
		seen[canon] = true
		out = append(out, canon)
		if len(out) > maxPortRecs {
			return "", fmt.Errorf("слишком много портов — не больше %d записей", maxPortRecs)
		}
	}
	return strings.Join(out, ","), nil
}

// scanBodyPorts extracts the ports a strategy body names (router: _zp_scan).
// Profiles are delimited by --new; --filter-tcp/--filter-udp values are
// collected in first-appearance order with duplicates collapsed. A profile
// that desyncs without any filter — or a filter whose value is empty or
// carries a ~ or * pattern — makes that protocol a wildcard: the strategy
// reaches every port and the sync leaves that protocol's ports alone.
// Comment lines (#…) never contribute, like in the router's awk.
func scanBodyPorts(body []string) (tcp, udp string, wildTCP, wildUDP bool) {
	var tset, uset []string
	tseen, useen := map[string]bool{}, map[string]bool{}
	add := func(proto byte, v string) {
		if v == "" || strings.ContainsAny(v, "~*") {
			if proto == 't' {
				wildTCP = true
			} else {
				wildUDP = true
			}
			return
		}
		for _, tok := range strings.Split(v, ",") {
			if tok == "" {
				continue
			}
			if proto == 't' {
				if !tseen[tok] {
					tseen[tok] = true
					tset = append(tset, tok)
				}
			} else if !useen[tok] {
				useen[tok] = true
				uset = append(uset, tok)
			}
		}
	}
	des, ht, hu := false, false, false
	var pend byte
	flush := func() {
		if des && !ht && !hu {
			wildTCP, wildUDP = true, true
		}
		des, ht, hu = false, false, false
	}
	for _, line := range body {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		for _, x := range strings.Fields(l) {
			if pend != 0 {
				add(pend, x)
				pend = 0
				continue
			}
			switch {
			case x == "--new":
				flush()
			case strings.HasPrefix(x, "--filter-tcp="):
				ht = true
				add('t', x[len("--filter-tcp="):])
			case x == "--filter-tcp":
				ht = true
				pend = 't'
			case strings.HasPrefix(x, "--filter-udp="):
				hu = true
				add('u', x[len("--filter-udp="):])
			case x == "--filter-udp":
				hu = true
				pend = 'u'
			case strings.HasPrefix(x, "--dpi-desync"), strings.HasPrefix(x, "--lua-desync"):
				des = true
			}
		}
	}
	flush()
	return strings.Join(tset, ","), strings.Join(uset, ","), wildTCP, wildUDP
}

// ownPorts resolves the user's own ports (router: _zp_own_load): the stored
// list once captured, otherwise whatever the current ports hold that the
// strategy does not explain.
func ownPorts(s app.Settings, stTCP, stUDP string) (string, string) {
	if s.PortsOwnSet && !s.PortsManual {
		return normPorts(s.PortsOwnTCP), normPorts(s.PortsOwnUDP)
	}
	return diffPorts(s.PortsTCP, stTCP), diffPorts(s.PortsUDP, stUDP)
}

// testInProgress mirrors the router's TEST_BACKUP check: while a strategy
// test owns the body and the ports, the sync and the ports editor stand down.
func testInProgress() bool { return app.Exists(app.P("state", "strategy_test.backup")) }

// SyncPorts reconciles Settings.PortsTCP/UDP with the current strategy
// (router: _zp_sync, run from zapret_restart) and reports whether the stored
// ports changed. Manual mode, a running test and a missing strategy leave
// the ports alone. The first sync also captures the own ports.
func SyncPorts() bool {
	s := app.S()
	if s.PortsManual || testInProgress() {
		return false
	}
	body := LoadBody()
	if len(body) == 0 {
		return false
	}
	stTCP, stUDP, wildT, wildU := scanBodyPorts(body)
	ownTCP, ownUDP := ownPorts(s, stTCP, stUDP)
	changed := false
	app.Update(func(u *app.Settings) {
		if !u.PortsOwnSet {
			u.PortsOwnTCP, u.PortsOwnUDP, u.PortsOwnSet = ownTCP, ownUDP, true
		}
		if !wildT {
			if tgt := unionPorts(stTCP, ownTCP); tgt != "" && tgt != normPorts(u.PortsTCP) {
				u.PortsTCP, changed = tgt, true
			}
		}
		if !wildU {
			if tgt := unionPorts(stUDP, ownUDP); tgt != "" && tgt != normPorts(u.PortsUDP) {
				u.PortsUDP, changed = tgt, true
			}
		}
	})
	return changed
}

// PortsInfo is the panel view of the ports (router: zapret_ports_get).
type PortsInfo struct {
	Installed bool   `json:"installed"`
	Sync      bool   `json:"sync"` // ports follow the strategy (not manual)
	Opt       bool   `json:"opt"`  // a strategy body exists
	TCP       string `json:"tcp"`  // effective ports, as stored
	UDP       string `json:"udp"`
	STCP      string `json:"s_tcp"` // ports the strategy names, scan order
	SUDP      string `json:"s_udp"`
	OwnTCP    string `json:"own_tcp"` // user's own ports, normalized
	OwnUDP    string `json:"own_udp"`
	MissTCP   string `json:"miss_tcp"` // strategy ports missing from the effective ones
	MissUDP   string `json:"miss_udp"`
	ExtraTCP  string `json:"extra_tcp"` // effective ports the strategy does not use
	ExtraUDP  string `json:"extra_udp"`
	TTCP      string `json:"t_tcp"` // target after a sync
	TUDP      string `json:"t_udp"`
	WildTCP   bool   `json:"wild_tcp"` // strategy reaches any TCP port
	WildUDP   bool   `json:"wild_udp"`
	Pending   bool   `json:"pending"` // sync on and the target differs from the effective set
	Nochange  bool   `json:"nochange"`
	Testing   bool   `json:"testing"`
	DefTCP    string `json:"def_tcp"`
	DefUDP    string `json:"def_udp"`
}

// GetPorts computes the panel view (router: _zp_json). It changes nothing.
func GetPorts() PortsInfo {
	s := app.S()
	body := LoadBody()
	stTCP, stUDP, wildT, wildU := scanBodyPorts(body)
	ownTCP, ownUDP := ownPorts(s, stTCP, stUDP)
	pi := PortsInfo{
		Installed: Installed(),
		Sync:      !s.PortsManual,
		Opt:       len(body) > 0,
		TCP:       s.PortsTCP, UDP: s.PortsUDP,
		STCP: stTCP, SUDP: stUDP,
		OwnTCP: ownTCP, OwnUDP: ownUDP,
		WildTCP: wildT, WildUDP: wildU,
		Nochange: Nochange(Join(body)),
		Testing:  testInProgress(),
		DefTCP:   defPortsTCP, DefUDP: defPortsUDP,
	}
	if !wildT {
		pi.MissTCP = diffPorts(stTCP, s.PortsTCP)
		pi.ExtraTCP = diffPorts(s.PortsTCP, stTCP)
		pi.TTCP = unionPorts(stTCP, ownTCP)
	}
	if !wildU {
		pi.MissUDP = diffPorts(stUDP, s.PortsUDP)
		pi.ExtraUDP = diffPorts(s.PortsUDP, stUDP)
		pi.TUDP = unionPorts(stUDP, ownUDP)
	}
	if pi.TTCP == "" {
		pi.TTCP = normPorts(s.PortsTCP)
	}
	if pi.TUDP == "" {
		pi.TUDP = normPorts(s.PortsUDP)
	}
	pi.Pending = pi.Sync && (pi.TTCP != normPorts(s.PortsTCP) || pi.TUDP != normPorts(s.PortsUDP))
	return pi
}

// SetPorts applies a ports edit from the panel (router: zapret_ports_set).
// In sync mode tcp/udp are the user's own ports; the effective ports are
// then re-derived from the strategy. In manual mode they are the effective
// ports themselves and the strategy sync turns off. If winws fails to start
// with the new ports, the previous state is restored.
func SetPorts(mode, tcp, udp string) (PortsInfo, error) {
	if !Installed() {
		return PortsInfo{}, fmt.Errorf("Zapret не установлен")
	}
	if mode != "sync" && mode != "manual" {
		return PortsInfo{}, fmt.Errorf("неизвестный режим")
	}
	if testInProgress() {
		return PortsInfo{}, fmt.Errorf("идёт тест стратегий — порты можно поменять, когда он закончится")
	}
	ctcp, err := cleanPorts(tcp)
	if err != nil {
		return PortsInfo{}, fmt.Errorf("TCP: %w", err)
	}
	cudp, err := cleanPorts(udp)
	if err != nil {
		return PortsInfo{}, fmt.Errorf("UDP: %w", err)
	}
	if len(LoadBody()) == 0 {
		return PortsInfo{}, fmt.Errorf("в конфигурации не найден блок NFQWS_OPT")
	}
	old := app.S()
	changed := false
	if mode == "sync" {
		app.Update(func(u *app.Settings) {
			u.PortsOwnTCP, u.PortsOwnUDP, u.PortsOwnSet = normPorts(ctcp), normPorts(cudp), true
			u.PortsManual = false
		})
		changed = SyncPorts()
	} else {
		if ctcp == "" && cudp == "" {
			return PortsInfo{}, fmt.Errorf("укажите хотя бы один порт TCP или UDP")
		}
		changed = normPorts(ctcp) != normPorts(old.PortsTCP) || normPorts(cudp) != normPorts(old.PortsUDP)
		app.Update(func(u *app.Settings) {
			u.PortsManual = true
			u.PortsTCP, u.PortsUDP = ctcp, cudp
		})
	}
	if changed {
		if err := Restart(); err != nil {
			app.Update(func(u *app.Settings) {
				u.PortsTCP, u.PortsUDP = old.PortsTCP, old.PortsUDP
				u.PortsOwnTCP, u.PortsOwnUDP, u.PortsOwnSet = old.PortsOwnTCP, old.PortsOwnUDP, old.PortsOwnSet
				u.PortsManual = old.PortsManual
			})
			_ = Restart()
			return PortsInfo{}, fmt.Errorf("Zapret не запустился с этими портами — прежние порты возвращены")
		}
	}
	return GetPorts(), nil
}
