package transport

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/internal/privacy/ech"
	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/protocol"
	"golang.org/x/crypto/cryptobyte"
)

// ErrClientHelloPolicy never includes the observed names or handshake bytes.
var ErrClientHelloPolicy = errors.New("initial TLS ClientHello violates ECH policy")

// NewGuardedECHManager restricts the supplied ECH keys to the expected
// public name, requires ECH on the first attempt and independently checks the
// initial outbound ClientHello before releasing any TLS bytes to the socket.
// publicName is the service operator's expected ECH public name. It must
// differ from the protected name. Trust the ECH keys separately: an SNI
// check does not authenticate a key or prove that the server accepted ECH.
// Rejection is terminal by default. AllowECHFallback is an explicit legacy
// exception and cannot be combined with mandatory ECH.
func NewGuardedECHManager(target protocol.Target, roots *x509.CertPool, policy ConnectionPolicy, publicName string) (*ConnectionManager, error) {
	if !ValidPublicName(target.Hostname, publicName) {
		return nil, ErrClientHelloPolicy
	}
	if len(policy.ECHConfigList) == 0 {
		return nil, ErrHTTPSECHRequired
	}
	selected, err := ech.ForPublicName(policy.ECHConfigList, publicName)
	if err != nil || len(selected) == 0 {
		return nil, ErrClientHelloPolicy
	}
	policy.ECHConfigList = selected
	m, err := NewConnectionManager(target, roots, policy)
	if err != nil {
		return nil, err
	}
	rawDial := m.dial
	// The validated, non-empty list selects ECH in NewConnectionManager.
	// Never prepare an unprotected retry for a strict policy.
	if policy.AllowECHFallback {
		fallbackConfig := m.config.Clone()
		fallbackConfig.EncryptedClientHelloConfigList = nil
		fallbackConfig.VerifyConnection = nil
		m.echFallback = &echFallback{config: fallbackConfig, dial: rawDial}
	}
	m.padRequest = true
	m.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := rawDial(ctx, network, address)
		if err != nil || conn == nil {
			return conn, err
		}
		return &helloGuard{Conn: conn, allowed: publicName}, nil
	}
	return m, nil
}

const (
	echFallbackMinDelay = 8 * time.Millisecond
	echFallbackJitter   = 32 * time.Millisecond
)

// echFallbackDelay spreads the single plain-TLS retry over a 32 ms window.
// A fixed offset would make the retry timing itself a stable traffic mark.
func echFallbackDelay() time.Duration {
	var b [4]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		return echFallbackMinDelay + echFallbackJitter/2
	}
	return echFallbackMinDelay + time.Duration(binary.BigEndian.Uint32(b[:])%uint32(echFallbackJitter))
}

// echFallbackDelayFunc is replaced by deterministic tests only.
var echFallbackDelayFunc = echFallbackDelay

// ValidPublicName checks ASCII DNS identities for the visible part of TLS.
// A subdomain of the protected name would reveal the protected suffix.
func ValidPublicName(protected, visible string) bool {
	for _, name := range []string{protected, visible} {
		if !ValidHTTPSName(name) || strings.HasSuffix(name, ".") {
			return false
		}
		if _, err := netip.ParseAddr(name); err == nil {
			return false
		}
	}
	protected, visible = strings.ToLower(protected), strings.ToLower(visible)
	return protected != visible && !strings.HasSuffix(visible, "."+protected)
}

const (
	maxHelloWire = 96 << 10
	maxHelloBody = 80 << 10
)

// helloGuard wraps only the private TCP socket below crypto/tls. It never
// modifies records. Only the first flight is inspected. Later TLS messages,
// including any HelloRetryRequest handling, remain crypto/tls's responsibility.
type helloGuard struct {
	net.Conn
	allowed string

	mu      sync.Mutex
	wire    []byte
	offset  int
	hello   []byte
	passed  bool
	failure error
}

// ECHClientHelloWritten reports whether the complete guarded ECH ClientHello
// was already written to the socket. It is the positive marker used to narrow
// the generic handshake_failure_on_client_hello class.
func (g *helloGuard) ECHClientHelloWritten() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.passed
}

func (g *helloGuard) Write(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failure != nil {
		return 0, g.failure
	}
	if g.passed {
		return g.Conn.Write(p)
	}
	ready, err := g.collect(p)
	if err == nil && !ready {
		// Copy retained data before returning. A partial hello is never
		// flushed by Close or sent after rejection.
		return len(p), nil
	}
	if err == nil {
		var n int
		n, err = g.Conn.Write(g.wire)
		if err == nil && n != len(g.wire) {
			err = io.ErrShortWrite
		}
	}
	g.wire, g.hello = nil, nil
	if err != nil {
		g.failure = err
		_ = g.Conn.Close()
		return 0, err
	}
	g.passed = true
	return len(p), nil
}

func (g *helloGuard) collect(p []byte) (bool, error) {
	if len(p) > maxHelloWire-len(g.wire) {
		return false, ErrClientHelloPolicy
	}
	g.wire = append(g.wire, p...)
	for len(g.wire)-g.offset >= 5 {
		record := g.wire[g.offset:]
		size := int(binary.BigEndian.Uint16(record[3:5]))
		version := binary.BigEndian.Uint16(record[1:3])
		if record[0] != 22 || (version != tls.VersionTLS10 && version != tls.VersionTLS12) ||
			size == 0 || size > 1<<14 || size > maxHelloWire-g.offset-5 {
			return false, ErrClientHelloPolicy
		}
		if len(record) < 5+size {
			break
		}
		g.hello = append(g.hello, record[5:5+size]...)
		g.offset += 5 + size
		if len(g.hello) < 4 {
			continue
		}
		length := int(g.hello[1])<<16 | int(g.hello[2])<<8 | int(g.hello[3])
		if g.hello[0] != 1 || length > maxHelloBody || len(g.hello) > length+4 {
			return false, ErrClientHelloPolicy
		}
		if len(g.hello) == length+4 {
			if g.offset != len(g.wire) || !matchesOuterHello(g.hello[4:], g.allowed) {
				return false, ErrClientHelloPolicy
			}
			return true, nil
		}
	}
	if len(g.wire) == maxHelloWire {
		return false, ErrClientHelloPolicy
	}
	return false, nil
}

func matchesOuterHello(body cryptobyte.String, allowed string) bool {
	var legacy uint16
	var sid, suites, compression, extensions cryptobyte.String
	if !body.ReadUint16(&legacy) || legacy != tls.VersionTLS12 || !body.Skip(32) ||
		!body.ReadUint8LengthPrefixed(&sid) || len(sid) > 32 ||
		!body.ReadUint16LengthPrefixed(&suites) || len(suites) < 2 || len(suites)%2 != 0 ||
		!body.ReadUint8LengthPrefixed(&compression) || len(compression) != 1 || compression[0] != 0 ||
		!body.ReadUint16LengthPrefixed(&extensions) || !body.Empty() {
		return false
	}
	seen := make(map[uint16]bool)
	for !extensions.Empty() {
		var kind uint16
		var data cryptobyte.String
		if !extensions.ReadUint16(&kind) || seen[kind] || !extensions.ReadUint16LengthPrefixed(&data) {
			return false
		}
		seen[kind] = true
		switch kind {
		case 0: // Exactly one host_name, no other entries.
			var names, host cryptobyte.String
			var nameType uint8
			if !data.ReadUint16LengthPrefixed(&names) || !data.Empty() ||
				!names.ReadUint8(&nameType) || nameType != 0 ||
				!names.ReadUint16LengthPrefixed(&host) || !names.Empty() ||
				!equalASCIIFold(string(host), allowed) {
				return false
			}
		case 0xfe0d: // RFC 9849 section 5, initial ClientHelloOuter.
			var form uint8
			var enc, payload cryptobyte.String
			if !data.ReadUint8(&form) || form != 0 || !data.Skip(5) ||
				!data.ReadUint16LengthPrefixed(&enc) || enc.Empty() ||
				!data.ReadUint16LengthPrefixed(&payload) || payload.Empty() || !data.Empty() {
				return false
			}
		}
	}
	return seen[0] && seen[0xfe0d]
}
