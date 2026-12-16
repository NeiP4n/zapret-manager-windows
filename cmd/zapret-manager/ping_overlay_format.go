package main

import (
	"fmt"
	"github.com/zapretmanager/zmwin/internal/monitor"
	"path/filepath"
	"strings"
)

// An unavailable socket or ICMP response stays unknown.
func focusedPing(path string, snapshot monitor.Snapshot) string {
	if path == "" {
		return "Окно · —"
	}
	name := filepath.Base(path)
	delay := "—"
	for _, row := range snapshot.Rows {
		if strings.EqualFold(row.Path, path) && row.Ping != nil {
			delay = fmt.Sprintf("%d мс", *row.Ping)
			break
		}
	}
	return name + " · " + delay
}

// Reserve the same space for every numeric reading. Changing 9 to 10 ms
// must not resize the overlay or move its anchor across the screen.
func pingSlotText(mode, text string) string {
	if mode == "focus" {
		if i := strings.LastIndex(text, " · "); i >= 0 {
			return text[:i] + " · 9999 мс"
		}
		return text
	}
	return "Ping 9999 мс"
}
