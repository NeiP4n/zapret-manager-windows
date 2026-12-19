package web

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/astra"
)

func checkASTRA(j *app.Job) error {
	j.Say("==> Проверяем локальное соединение ASTRA %s с TLS 1.3", astra.Revision)
	if err := astra.Check(j.Ctx()); err != nil {
		if e := j.Ctx().Err(); e != nil {
			return errors.New("Проверка ASTRA отменена.")
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("время локальной проверки ASTRA истекло")
		}
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "listen" {
			return errors.New("Windows не разрешила открыть локальный порт для проверки ASTRA")
		}
		return errors.New("не удалось подтвердить локальное соединение ASTRA с TLS 1.3")
	}
	j.Say("==> Проверка пройдена. Имя сервера и сертификат подтверждены, получен ответ HTTPS.")
	return nil
}

// GitHub redirects the release URL to its asset origin. The bootstrap transport
// can receive that cross-origin redirect. ASTRA only handles the approved asset
// and applies its own same-origin redirect rule thereafter.
type releaseTransport struct {
	bootstrap http.RoundTripper
	proxy     func(*http.Request) (*url.URL, error)
	resolve   func(context.Context, string) ([]netip.AddrPort, error)
	roots     func() (*x509.CertPool, error)
}

func (t releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.Body != nil || r.URL.Scheme != "https" || r.URL.User != nil || r.URL.Opaque != "" || (r.Host != "" && r.Host != r.URL.Host) {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, errors.New("недопустимый запрос CLI")
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if r.URL.Host == "github.com" {
		return t.bootstrap.RoundTrip(r)
	}
	if !allowConsoleRedirect(r.URL) {
		return nil, errors.New("недопустимый адрес CLI")
	}
	proxy, err := t.proxy(r)
	if err != nil {
		return nil, err
	}
	// Respect HTTPS_PROXY before any local DNS lookup. Never retry a failed
	// ASTRA exchange over another transport.
	if proxy != nil {
		return t.bootstrap.RoundTrip(r)
	}
	endpoints, err := t.resolve(r.Context(), r.URL.Hostname())
	if err != nil {
		return nil, err
	}
	roots, err := t.roots()
	if err != nil {
		return nil, err
	}
	return astra.Native(r, endpoints, roots)
}

func resolveConsoleAsset(ctx context.Context, host string) ([]netip.AddrPort, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	return assetEndpoints(ips)
}

func assetEndpoints(ips []netip.Addr) ([]netip.AddrPort, error) {
	var endpoints []netip.AddrPort
	shared := netip.MustParsePrefix("100.64.0.0/10")
	for _, ip := range ips {
		ip = ip.Unmap()
		if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() || shared.Contains(ip) {
			continue
		}
		addr := netip.AddrPortFrom(ip, 443)
		if !slices.Contains(endpoints, addr) {
			endpoints = append(endpoints, addr)
		}
		if len(endpoints) == astra.MaxEndpoints {
			break
		}
	}
	if len(endpoints) == 0 {
		return nil, errors.New("нет доступных адресов релиза CLI")
	}
	return endpoints, nil
}
