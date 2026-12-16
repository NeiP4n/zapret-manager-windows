package app

import (
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"
)

type PingPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

var pingPositionPreview struct {
	sync.Mutex
	position PingPosition
	until    time.Time
}

// PreviewPingPosition is transient and never writes settings to disk.
func PreviewPingPosition(p PingPosition) error {
	if p.X < 0 || p.X > 1000 || p.Y < 0 || p.Y > 1000 {
		return fmt.Errorf("некорректное положение пинга")
	}
	pingPositionPreview.Lock()
	defer pingPositionPreview.Unlock()
	pingPositionPreview.position, pingPositionPreview.until = p, time.Now().Add(750*time.Millisecond)
	return nil
}

func ReadPingPositionPreview() *PingPosition {
	pingPositionPreview.Lock()
	defer pingPositionPreview.Unlock()
	if time.Now().After(pingPositionPreview.until) {
		return nil
	}
	p := pingPositionPreview.position
	return &p
}

func ClearPingPositionPreview() {
	pingPositionPreview.Lock()
	defer pingPositionPreview.Unlock()
	pingPositionPreview.until = time.Time{}
}

type PingOverlay struct {
	Screen      string `json:"screen"`
	Enabled     bool   `json:"enabled"`
	Opacity     int    `json:"opacity"`
	Mode        string `json:"mode"`
	Transparent bool   `json:"transparent"`
	VPNPanel    bool   `json:"vpn_panel"`
	Target      string `json:"target"`
	Font        string `json:"font"`
	Size        int    `json:"size"`
	X           int    `json:"x"`
	Y           int    `json:"y"`
}

var pingHostPattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)

func (p PingOverlay) Normalized() PingOverlay {
	if p.Screen != "primary" {
		p.Screen = "active"
	}
	if p.Opacity < 20 || p.Opacity > 100 {
		p.Opacity = 100
	}
	if p.Mode != "focus" {
		p.Mode = "server"
	}
	if p.Target == "" {
		p.Target = "1.1.1.1"
	}
	if p.Font != "Segoe UI" && p.Font != "Consolas" && p.Font != "Arial" {
		p.Font = "Segoe UI"
	}
	if p.Size < 12 || p.Size > 48 {
		p.Size = 18
	}
	if p.X < 0 {
		p.X = 0
	}
	if p.X > 1000 {
		p.X = 1000
	}
	if p.Y < 0 {
		p.Y = 0
	}
	if p.Y > 1000 {
		p.Y = 1000
	}
	return p
}

func (p PingOverlay) Validate() error {
	host := strings.TrimSpace(p.Target)
	if len(host) == 0 || len(host) > 253 || (net.ParseIP(host) == nil && !pingHostPattern.MatchString(host)) {
		return fmt.Errorf("укажите IP-адрес или имя сервера без протокола и порта")
	}
	if p.Size < 12 || p.Size > 48 || p.X < 0 || p.X > 1000 || p.Y < 0 || p.Y > 1000 {
		return fmt.Errorf("некорректный размер или положение пинга")
	}
	return nil
}
