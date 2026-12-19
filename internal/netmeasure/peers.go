package netmeasure

import "net/netip"

var synthetic = netip.MustParsePrefix("198.18.0.0/15")

const (
	Remote  = "remote"
	Local   = "local"
	Fake    = "fake_ip"
	UDP     = "udp_no_peer"
	Unknown = "unknown"
)

func PeerKind(s string) string {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return Unknown
	}
	ip = ip.Unmap()
	if synthetic.Contains(ip) {
		return Fake
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return Local
	}
	if !ip.IsGlobalUnicast() {
		return Unknown
	}
	return Remote
}

type Plan struct {
	Address string
	State   string
	Peers   []string
	TCP     *int
}

func Choose(addrs []string, rtts map[string]int, udp bool) Plan {
	p := Plan{State: Unknown}
	if udp {
		p.State = UDP
	}
	seen := map[string]bool{}
	for _, addr := range addrs {
		switch PeerKind(addr) {
		case Remote:
			if n, ok := rtts[addr]; ok && n >= 0 {
				return Plan{Address: addr, State: "tcp", TCP: &n}
			}
			if !seen[addr] && len(p.Peers) < 2 {
				p.Peers = append(p.Peers, addr)
				seen[addr] = true
			}
		case Fake:
			if p.State != Fake {
				p.State, p.Address = Fake, addr
			}
		case Local:
			if p.State != Fake && p.State != Local {
				p.State, p.Address = Local, addr
			}
		}
	}
	if len(p.Peers) > 0 {
		p.State, p.Address = "no_reply", p.Peers[0]
	}
	return p
}
