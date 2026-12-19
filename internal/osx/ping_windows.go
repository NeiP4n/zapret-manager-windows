//go:build windows

package osx

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func PingIPv4(ctx context.Context, host string) (int, error) {
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return 0, fmt.Errorf("нет IPv4-адреса")
	}
	ip := ips[0].To4()
	if ip == nil {
		return 0, fmt.Errorf("нет IPv4-адреса")
	}
	create := iphlpapi.NewProc("IcmpCreateFile")
	closeProc := iphlpapi.NewProc("IcmpCloseHandle")
	send := iphlpapi.NewProc("IcmpSendEcho")
	h, _, _ := create.Call()
	if h == ^uintptr(0) || h == 0 {
		return 0, fmt.Errorf("не удалось открыть ICMP")
	}
	defer closeProc.Call(h)
	timeout := 1000
	if deadline, ok := ctx.Deadline(); ok {
		remaining := int(time.Until(deadline) / time.Millisecond)
		if remaining < timeout {
			timeout = remaining
		}
	}
	if timeout < 1 {
		return 0, context.DeadlineExceeded
	}
	data := [4]byte{'Z', 'M', 'P', 'G'}
	var reply [64]uint64
	n, _, _ := send.Call(h, uintptr(binary.LittleEndian.Uint32(ip)), uintptr(unsafe.Pointer(&data[0])), 4, 0,
		uintptr(unsafe.Pointer(&reply[0])), unsafe.Sizeof(reply), uintptr(timeout))
	if n == 0 {
		return 0, fmt.Errorf("нет ответа ICMP")
	}
	raw := (*[512]byte)(unsafe.Pointer(&reply[0]))
	if binary.LittleEndian.Uint32(raw[4:8]) != 0 {
		return 0, fmt.Errorf("ICMP недоступен")
	}
	return int(binary.LittleEndian.Uint32(raw[8:12])), nil
}

// PingHost supports IPv4 and global IPv6 addresses. For hostnames, prefer
// IPv4 when both families are available.
func PingHost(ctx context.Context, host string) (int, error) {
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return 0, fmt.Errorf("адрес не найден")
	}
	for _, a := range addrs {
		if a.IP.To4() != nil {
			return PingIPv4(ctx, a.IP.String())
		}
	}
	ip := addrs[0].IP.To16()
	if ip == nil || addrs[0].IP.IsLinkLocalUnicast() {
		return 0, fmt.Errorf("IPv6-адрес требует указания интерфейса")
	}
	// A UDP connect selects the local source address without sending a datagram.
	conn, err := net.DialUDP("udp6", nil, &net.UDPAddr{IP: ip, Port: 9})
	if err != nil {
		return 0, fmt.Errorf("нет маршрута IPv6")
	}
	srcIP := conn.LocalAddr().(*net.UDPAddr).IP.To16()
	conn.Close()
	if srcIP == nil {
		return 0, fmt.Errorf("нет исходного IPv6-адреса")
	}
	type sockaddr6 struct {
		Family, Port uint16
		Flow         uint32
		Addr         [16]byte
		Scope        uint32
	}
	src, dst := sockaddr6{Family: windows.AF_INET6}, sockaddr6{Family: windows.AF_INET6}
	copy(src.Addr[:], srcIP)
	copy(dst.Addr[:], ip)
	h, _, _ := iphlpapi.NewProc("Icmp6CreateFile").Call()
	if h == ^uintptr(0) || h == 0 {
		return 0, fmt.Errorf("не удалось открыть ICMPv6")
	}
	defer iphlpapi.NewProc("IcmpCloseHandle").Call(h)
	timeout := 1000
	if deadline, ok := ctx.Deadline(); ok {
		if rem := int(time.Until(deadline) / time.Millisecond); rem < timeout {
			timeout = rem
		}
	}
	if timeout < 1 {
		return 0, context.DeadlineExceeded
	}
	data := [4]byte{'Z', 'M', 'P', 'G'}
	var reply [64]uint64
	n, _, _ := iphlpapi.NewProc("Icmp6SendEcho2").Call(h, 0, 0, 0, uintptr(unsafe.Pointer(&src)), uintptr(unsafe.Pointer(&dst)),
		uintptr(unsafe.Pointer(&data[0])), 4, 0, uintptr(unsafe.Pointer(&reply[0])), unsafe.Sizeof(reply), uintptr(timeout))
	if n == 0 {
		return 0, fmt.Errorf("нет ответа ICMPv6")
	}
	raw := (*[512]byte)(unsafe.Pointer(&reply[0]))
	if binary.LittleEndian.Uint32(raw[28:32]) != 0 {
		return 0, fmt.Errorf("ICMPv6 недоступен")
	}
	return int(binary.LittleEndian.Uint32(raw[32:36])), nil
}
