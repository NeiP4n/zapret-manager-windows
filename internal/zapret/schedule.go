package zapret

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Autobest schedule: several times a day and/or every N hours from the
// first time, optionally only on chosen weekdays (1=Mon .. 7=Sun).

func ParseAutobestTimes(csv string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(csv, ",") {
		part = strings.TrimSpace(part)
		if part == "" || part == "off" {
			continue
		}
		var h, m int
		if len(part) != 5 || part[2] != ':' {
			return nil, fmt.Errorf("bad time %q", part)
		}
		if n, _ := fmt.Sscanf(part, "%d:%d", &h, &m); n != 2 || h < 0 || h > 23 || m < 0 || m > 59 || fmt.Sprintf("%02d:%02d", h, m) != part {
			return nil, fmt.Errorf("неверное время %q", part)
		}
		t := fmt.Sprintf("%02d:%02d", h, m)
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out, nil
}

func ParseAutobestDays(csv string) (map[int]bool, error) {
	out := map[int]bool{}
	for _, part := range strings.Split(csv, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		d, err := strconv.Atoi(part)
		if err != nil || d < 1 || d > 7 {
			return nil, fmt.Errorf("неверный день недели %q", part)
		}
		out[d] = true
	}
	return out, nil
}

func autobestDayOK(days map[int]bool, t time.Time) bool {
	if len(days) == 0 {
		return true
	}
	d := int(t.Weekday())
	if d == 0 {
		d = 7
	}
	return days[d]
}

// AutobestSlots expands times + interval into the day's HH:MM slots.
func AutobestSlots(times []string, intervalH int) []string {
	set := map[string]bool{}
	var out []string
	add := func(t string) {
		if !set[t] {
			set[t] = true
			out = append(out, t)
		}
	}
	for _, t := range times {
		add(t)
	}
	if intervalH > 0 && len(times) > 0 {
		var h, m int
		fmt.Sscanf(times[0], "%d:%d", &h, &m)
		for x := h + intervalH; x < 24; x += intervalH {
			add(fmt.Sprintf("%02d:%02d", x, m))
		}
	}
	sort.Strings(out)
	return out
}

// AutobestDue reports whether a run is due at now, given the last run time.
// A 15-minute catch-up window covers sleep and a busy job at the slot
// minute; a run at or after the slot suppresses repeats.
func AutobestDue(now time.Time, times []string, intervalH int, days map[int]bool, lastRun time.Time) bool {
	if !autobestDayOK(days, now) {
		return false
	}
	for _, slot := range AutobestSlots(times, intervalH) {
		var h, m int
		fmt.Sscanf(slot, "%d:%d", &h, &m)
		at := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
		if !now.Before(at) && now.Before(at.Add(15*time.Minute)) {
			return lastRun.IsZero() || lastRun.Before(at)
		}
	}
	return false
}

// AutobestNext returns the next scheduled run after now, or zero time.
func AutobestNext(now time.Time, times []string, intervalH int, days map[int]bool) time.Time {
	slots := AutobestSlots(times, intervalH)
	if len(slots) == 0 {
		return time.Time{}
	}
	for add := 0; add < 8; add++ {
		day := time.Date(now.Year(), now.Month(), now.Day()+add, 0, 0, 0, 0, now.Location())
		if !autobestDayOK(days, day) {
			continue
		}
		for _, slot := range slots {
			var h, m int
			fmt.Sscanf(slot, "%d:%d", &h, &m)
			cand := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, now.Location())
			if cand.After(now) {
				return cand
			}
		}
	}
	return time.Time{}
}
