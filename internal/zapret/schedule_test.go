package zapret

import (
	"testing"
	"time"
)

func TestAutobestSchedule(t *testing.T) {
	times, err := ParseAutobestTimes("22:00, 04:00,04:00")
	if err != nil || len(times) != 2 || times[0] != "04:00" {
		t.Fatalf("times=%v err=%v", times, err)
	}
	if _, err := ParseAutobestTimes("25:00"); err == nil {
		t.Fatal("bad time accepted")
	}
	days, err := ParseAutobestDays("1,3,5")
	if err != nil || len(days) != 3 {
		t.Fatalf("days=%v err=%v", days, err)
	}
	if _, err := ParseAutobestDays("8"); err == nil {
		t.Fatal("bad day accepted")
	}
	slots := AutobestSlots([]string{"04:30"}, 6)
	if len(slots) != 4 || slots[3] != "22:30" {
		t.Fatalf("slots=%v", slots)
	}
	mon := time.Date(2026, 12, 14, 4, 30, 0, 0, time.Local) // Monday
	if !AutobestDue(mon, []string{"04:30"}, 6, days, time.Time{}) {
		t.Fatal("monday slot not due")
	}
	if AutobestDue(mon, []string{"04:30"}, 6, days, mon) {
		t.Fatal("same-minute repeat due")
	}
	tue := mon.AddDate(0, 0, 1)
	if AutobestDue(tue, []string{"04:30"}, 6, days, time.Time{}) {
		t.Fatal("tuesday due despite days")
	}
	next := AutobestNext(mon, []string{"04:30"}, 6, days)
	if next.Format("15:04") != "10:30" {
		t.Fatalf("next=%v", next)
	}
	next = AutobestNext(tue, []string{"04:30"}, 0, days)
	if next.Weekday() != time.Wednesday {
		t.Fatalf("next day=%v", next)
	}
	if !AutobestNext(mon, nil, 0, nil).IsZero() {
		t.Fatal("empty schedule has next")
	}
}
