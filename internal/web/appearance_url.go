package web

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const maxAppearanceMediaBytes = 5 << 20

var appearanceBlockedPrefixes = func() []netip.Prefix {
	raw := []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
		"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
		"192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"::/128", "::1/128", "64:ff9b:1::/48", "100::/64", "2001::/23",
		"2001:db8::/32", "2002::/16", "fc00::/7", "fe80::/10", "ff00::/8",
	}
	out := make([]netip.Prefix, 0, len(raw))
	for _, value := range raw {
		out = append(out, netip.MustParsePrefix(value))
	}
	return out
}()

func downloadAppearanceMedia(raw string, allowLocal ...bool) ([]byte, error) {
	if len(raw) > 8192 {
		return nil, fmt.Errorf("ссылка слишком длинная")
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, fmt.Errorf("вставьте прямую HTTP- или HTTPS-ссылку на файл")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	local := len(allowLocal) > 0 && allowLocal[0]
	origin := appearanceOrigin(u)
	synthetic := u.Scheme == "https" && net.ParseIP(u.Hostname()) == nil
	if err := validateAppearanceHostPolicy(ctx, u.Hostname(), local, synthetic); err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 7 * time.Second, KeepAlive: 10 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("неверный адрес сервера файла")
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("не удалось найти адрес сервера файла")
			}
			var lastErr error
			for _, candidate := range ips {
				ip, ok := netip.AddrFromSlice(candidate.IP)
				sameOrigin := strings.EqualFold(net.JoinHostPort(host, port), origin)
				if !ok || !appearanceMediaIPAllowed(ip, local && sameOrigin, synthetic && net.ParseIP(host) == nil) {
					continue
				}
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			if lastErr != nil {
				return nil, fmt.Errorf("не удалось подключиться к серверу файла: %w", lastErr)
			}
			return nil, fmt.Errorf("ссылка ведёт на локальный или зарезервированный адрес")
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return fmt.Errorf("слишком много перенаправлений")
		}
		if len(via) > 0 && via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return fmt.Errorf("ссылка перенаправляет на незащищённое HTTP-соединение")
		}
		if req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") {
			return fmt.Errorf("небезопасное перенаправление ссылки")
		}
		same := appearanceOrigin(req.URL) == origin
		return validateAppearanceHostPolicy(req.Context(), req.URL.Hostname(), local && same,
			synthetic && req.URL.Scheme == "https" && net.ParseIP(req.URL.Hostname()) == nil)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("неверная ссылка на файл")
	}
	req.Header.Set("User-Agent", "ZapretManager/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("не удалось скачать файл по ссылке: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("сервер файла ответил: %s", resp.Status)
	}
	if resp.ContentLength > maxAppearanceMediaBytes {
		return nil, fmt.Errorf("фоновый файл должен быть не больше 5 МБ")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAppearanceMediaBytes+1))
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать файл по ссылке: %w", err)
	}
	if len(b) == 0 {
		return nil, fmt.Errorf("сервер прислал пустой файл")
	}
	if len(b) > maxAppearanceMediaBytes {
		return nil, fmt.Errorf("фоновый файл должен быть не больше 5 МБ")
	}
	if appearanceMediaExt(b) == "" {
		return nil, fmt.Errorf("по ссылке должен быть прямой файл PNG, JPEG, GIF, WebP, MP4 или WebM")
	}
	return b, nil
}

// Only the explicitly selected origin may reach private addresses. HTTPS
// hostnames may use the benchmarking range returned by some local DNS proxies;
// TLS certificate verification remains enabled for those connections.
func appearanceOrigin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return strings.ToLower(net.JoinHostPort(u.Hostname(), port))
}

func appearanceMediaIPAllowed(ip netip.Addr, local, synthetic bool) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	if local && (ip.IsPrivate() || ip.IsLoopback()) && !ip.IsLinkLocalUnicast() {
		return true
	}
	if (local || synthetic) && netip.MustParsePrefix("198.18.0.0/15").Contains(ip) {
		return true
	}
	return appearanceMediaIPPublic(ip)
}

func validateAppearanceMediaHost(ctx context.Context, host string) error {
	return validateAppearanceHostPolicy(ctx, host, false, false)
}

func validateAppearanceHostPolicy(ctx context.Context, host string, local, synthetic bool) error {
	if strings.TrimSpace(host) == "" {
		return fmt.Errorf("в ссылке не указан сервер файла")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("не удалось найти сервер по ссылке")
	}
	for _, item := range ips {
		ip, ok := netip.AddrFromSlice(item.IP)
		if ok && appearanceMediaIPAllowed(ip, local, synthetic) {
			return nil
		}
	}
	return fmt.Errorf("ссылка ведёт на локальный или зарезервированный адрес")
}

func appearanceMediaIPPublic(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range appearanceBlockedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
