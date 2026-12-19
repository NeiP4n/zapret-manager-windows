package web

import "testing"

func TestIndexThemeAttr(t *testing.T) {
	for _, tc := range []struct {
		theme string
		want  string
	}{
		{"", ` data-theme="dark"`},
		{"auto", ` data-theme="auto"`},
		{"dark", ` data-theme="dark"`},
		{"light", ` data-theme="light"`},
		{"ultrakill", ` data-theme="dark" data-skin="ultrakill"`},
		{"unknown", ` data-theme="dark"`},
	} {
		if got := indexThemeAttr(tc.theme); got != tc.want {
			t.Errorf("indexThemeAttr(%q) = %q, want %q", tc.theme, got, tc.want)
		}
	}
}
