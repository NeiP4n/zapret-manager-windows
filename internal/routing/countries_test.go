package routing

import "testing"

func TestCountryOf(t *testing.T) {
	cases := []struct{ name, code string }{
		{"🇳🇱 Нидерланды · Амстердам", "NL"},
		{"DE Frankfurt", "DE"},
		{"Германия · Берлин", "DE"},
		{"US New York", "US"},
		{"Финляндия", "FI"},
		{"netherlands-01", "NL"},
		{"Turkey Istanbul", "TR"},
		{"IN Mumbai", "IN"},
		{"🇯🇵 Япония", "JP"},
		{"Казахстан · Алматы", "KZ"},
		{"Сервер 42", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := CountryOf(tc.name); got.Code != tc.code {
			t.Errorf("CountryOf(%q) = %q, want %q", tc.name, got.Code, tc.code)
		}
	}
	if CountryOf("🇳🇱 Нидерланды").Flag != "🇳🇱" {
		t.Error("flag must come from the name emoji")
	}
	if CountryOf("Сервер 42").Flag != "🌐" {
		t.Error("unknown country flag must be 🌐")
	}
}
