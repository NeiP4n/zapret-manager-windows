//go:build windows

package osx

import (
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

type socketOwner struct {
	pid     uint32
	address string
	udp     bool
}

func networkOwners() []socketOwner {
	var out []socketOwner
	for _, table := range []struct {
		name               string
		family, class, row int
		ipv6, udp          bool
	}{
		{"GetExtendedTcpTable", windows.AF_INET, 5, 24, false, false},
		{"GetExtendedTcpTable", windows.AF_INET6, 5, 56, true, false},
		{"GetExtendedUdpTable", windows.AF_INET, 1, 12, false, true},
		{"GetExtendedUdpTable", windows.AF_INET6, 1, 28, true, true},
	} {
		proc := iphlpapi.NewProc(table.name)
		var size uint32
		proc.Call(0, uintptr(unsafe.Pointer(&size)), 0, uintptr(table.family), uintptr(table.class), 0)
		if size < 4 || size > 64<<20 {
			continue
		}
		var buf []byte
		for attempt := 0; attempt < 3; attempt++ {
			buf = make([]byte, size)
			r, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(table.family), uintptr(table.class), 0)
			if r == 0 {
				break
			}
			buf = nil
			if size < 4 || size > 64<<20 {
				break
			}
		}
		if len(buf) < 4 {
			continue
		}
		count := int(binary.LittleEndian.Uint32(buf[:4]))
		for i := 0; i < count; i++ {
			off := 4 + i*table.row
			if off+table.row > len(buf) {
				break
			}
			row := buf[off : off+table.row]
			u32 := func(n int) uint32 { return binary.LittleEndian.Uint32(row[n : n+4]) }
			var pid uint32
			var addr string
			if table.udp {
				if table.ipv6 {
					pid = u32(24)
				} else {
					pid = u32(8)
				}
			} else if table.ipv6 {
				if u32(48) != 5 {
					continue
				}
				pid = u32(52)
				addr = net.IP(row[24:40]).String()
			} else {
				if u32(0) != 5 {
					continue
				}
				pid = u32(20)
				addr = net.IP(row[12:16]).String()
			}
			if addr == "0.0.0.0" || addr == "::" {
				addr = ""
			}
			out = append(out, socketOwner{pid, addr, table.udp})
		}
	}
	return out
}

func UserNetworkApps() []NetworkApp {
	sessionProc := windows.NewLazySystemDLL("kernel32.dll").NewProc("ProcessIdToSessionId")
	root := strings.ToLower(filepath.Clean(os.Getenv("SystemRoot"))) + string(os.PathSeparator)
	type info struct {
		path    string
		allowed bool
	}
	pids := map[uint32]info{}
	apps := map[string]*NetworkApp{}
	addresses := map[string]map[string]bool{}
	for _, sock := range networkOwners() {
		inf, known := pids[sock.pid]
		if !known {
			var session uint32
			ok, _, _ := sessionProc.Call(uintptr(sock.pid), uintptr(unsafe.Pointer(&session)))
			if ok != 0 && session != 0 {
				path := processImagePath(int(sock.pid))
				if path != "" && !strings.HasPrefix(strings.ToLower(path), root) {
					inf = info{path, true}
				}
			}
			pids[sock.pid] = inf
		}
		if !inf.allowed {
			continue
		}
		key := strings.ToLower(inf.path)
		a := apps[key]
		if a == nil {
			a = &NetworkApp{Name: filepath.Base(inf.path), Path: inf.path}
			apps[key] = a
			addresses[key] = map[string]bool{}
		}
		a.UDP = a.UDP || sock.udp
		if sock.address != "" && len(addresses[key]) < 32 {
			addresses[key][sock.address] = true
		}
	}
	out := make([]NetworkApp, 0, len(apps))
	for key, a := range apps {
		for addr := range addresses[key] {
			a.Addresses = append(a.Addresses, addr)
		}
		sort.Slice(a.Addresses, func(i, j int) bool {
			vi, vj := net.ParseIP(a.Addresses[i]).To4() != nil, net.ParseIP(a.Addresses[j]).To4() != nil
			if vi != vj {
				return vi
			}
			return a.Addresses[i] < a.Addresses[j]
		})
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
