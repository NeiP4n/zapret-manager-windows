package main

import "testing"

// Package 1.3.4: the launcher's downgrade gate. The loop it closes: the
// panel updated the service to a newer version, then a hand-started older
// exe reinstalled itself over it and the panel offered the update again.
func TestShouldInstall(t *testing.T) {
	cases := []struct {
		name         string
		launched     string
		installed    string
		serviceExist bool
		want         bool
	}{
		{"ручной апгрейд новее", "1.3.4", "1.3.3", true, true},
		{"старый exe при живой новой установке", "1.2.0", "1.3.3", true, false},
		{"та же версия — ремонт", "1.3.3", "1.3.3", true, true},
		{"службы нет — первая установка", "1.2.0", "1.3.3", false, true},
		{"нет записи о версии", "1.2.0", "", true, true},
		{"v-префикс у установленной", "1.2.0", "v1.3.3", true, false},
	}
	for _, c := range cases {
		if got := shouldInstall(c.launched, c.installed, c.serviceExist); got != c.want {
			t.Errorf("%s: shouldInstall(%q, %q, %v) = %v, want %v",
				c.name, c.launched, c.installed, c.serviceExist, got, c.want)
		}
	}
}
