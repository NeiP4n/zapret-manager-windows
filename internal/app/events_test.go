package app

import "testing"

// Журнал событий (П11): порядок — новые сверху, объём ограничен 300.
func TestEventsOrderAndCap(t *testing.T) {
	needBase(t)
	Event("test", "первое событие")
	Event("test", "второе событие")
	got := Events(2)
	if len(got) != 2 || got[0].Text != "второе событие" || got[1].Text != "первое событие" {
		t.Fatalf("порядок событий: %+v", got)
	}
	if got[0].Ts == 0 || got[0].Kind != "test" {
		t.Fatalf("поля события: %+v", got[0])
	}
	for i := 0; i < maxEvents+10; i++ {
		Event("cap", "наполнение")
	}
	if all := Events(1000); len(all) != maxEvents {
		t.Fatalf("журнал не ограничен: %d записей вместо %d", len(all), maxEvents)
	}
}
