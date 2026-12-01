package hosts

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// File-level tests run against the sandboxed dev-hosts under ZM_BASE (Path()
// honours ZM_BASE), so they never touch a real installation.
func needBase(t *testing.T) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set ZM_BASE")
	}
	app.EnsureDirs()
	_ = Reset()
	autoClear()
	app.Remove(basePath())
}

// fakeList builds a minimal but valid downloaded list for a region.
func fakeList(region string) string {
	var b strings.Builder
	if region == "malw" {
		b.WriteString("### dns.malw.link: hosts file\n")
	} else {
		b.WriteString("### geohide.ru: hosts file\n# Регион серверов: " + strings.ToUpper(region) + "\n")
	}
	for i := 0; i < 25; i++ {
		fmt.Fprintf(&b, "203.0.113.1 h%d.example.com\n", i)
	}
	return b.String()
}

func TestSrcOf(t *testing.T) {
	cases := map[string]string{
		fakeList("eu"):   "eu",
		fakeList("us"):   "us",
		fakeList("malw"): "malw",
		"### geohide.ru: hosts file\n# Регион серверов: RU\n": "ru",
		"### geohide.ru: hosts file\n":                        "unknown",
		"127.0.0.1 localhost\n":                               "",
		"":                                                    "",
	}
	for text, want := range cases {
		if got := srcOf(text); got != want {
			t.Errorf("srcOf(%q…) = %q, want %q", text[:min(30, len(text))], got, want)
		}
	}
}

func TestValidateList(t *testing.T) {
	if err := validateList(fakeList("eu")); err != nil {
		t.Errorf("valid list rejected: %v", err)
	}
	if err := validateList("1.1.1.1 a.com\n2.2.2.2 b.com\n"); err == nil {
		t.Error("two-entry download accepted as a list")
	}
	if err := validateList(""); err == nil {
		t.Error("empty download accepted as a list")
	}
	if err := validateList("<html>404 Not Found</html>"); err == nil {
		t.Error("HTML page accepted as a list")
	}
}

// The preset blocks must survive a list replace, and for a hostname the list
// carries with another IP the preset's address must win (router: _hosts_overlay).
func TestComposeKeepsPresets(t *testing.T) {
	list := "### geohide.ru: hosts file\n# Регион серверов: EU\n1.2.3.4 ntc.party other.example.com\n5.6.7.8 plain.example.com\n"
	joined := strings.Join(compose(list, []string{"ntc"}, nil), "\n")
	if !strings.Contains(joined, "130.255.77.28 ntc.party") {
		t.Error("preset block missing on top of the list")
	}
	if strings.Contains(joined, "1.2.3.4 ntc.party") {
		t.Error("list entry for a preset hostname was not unclaimed")
	}
	if !strings.Contains(joined, "1.2.3.4 other.example.com") {
		t.Error("unclaim ate the other hostnames of the line")
	}
	if !strings.Contains(joined, "5.6.7.8 plain.example.com") {
		t.Error("plain list entry lost")
	}
}

func TestExtrasLines(t *testing.T) {
	base := fakeList("eu")
	cur := strings.Split(base, "\n")
	cur = append(cur, "#ntc.party", "130.255.77.28 ntc.party",
		"9.9.9.9 my.example.com", "# just a comment", "9.9.9.9 my.example.com")
	ex := extrasLines(cur, base)
	if len(ex) != 1 || ex[0] != "9.9.9.9 my.example.com" {
		t.Errorf("extras = %v, want only the user's own line", ex)
	}
}

func TestAutoStateRoundtrip(t *testing.T) {
	needBase(t)
	autoPut(autoState{Src: "malw", Last: 123, Err: "boom", Min: 42})
	st, ok := autoGet()
	if !ok || st.Src != "malw" || st.Last != 123 || st.Err != "boom" || st.Min != 42 {
		t.Errorf("autoGet = %+v, %v", st, ok)
	}
	autoClear()
	if _, ok := autoGet(); ok {
		t.Error("auto state survived autoClear")
	}
}

func TestSetAutoFlow(t *testing.T) {
	needBase(t)
	if _, err := SetAuto(true); err == nil || !strings.Contains(err.Error(), "сначала замените hosts") {
		t.Errorf("SetAuto on a plain hosts = %v, want the router's refusal", err)
	}
	if err := FileSet(fakeList("eu")); err != nil {
		t.Fatal(err)
	}
	st, err := SetAuto(true)
	if err != nil {
		t.Fatal(err)
	}
	if st.Auto != "eu" || st.GeoHide != "eu" {
		t.Errorf("status after SetAuto(true): auto=%q geohide=%q", st.Auto, st.GeoHide)
	}
	if baseSrc() != "eu" {
		t.Errorf("base src = %q, want eu (base rebuilt from the live file)", baseSrc())
	}
	st, err = SetAuto(false)
	if err != nil {
		t.Fatal(err)
	}
	if st.Auto != "" {
		t.Errorf("auto still %q after SetAuto(false)", st.Auto)
	}
}

func TestApplyListKeepsPresetsAndExtras(t *testing.T) {
	needBase(t)
	if _, err := Toggle("ntc"); err != nil {
		t.Fatal(err)
	}
	if _, err := applyList("us", fakeList("us"), []string{"9.9.9.9 my.example.com"}); err != nil {
		t.Fatal(err)
	}
	text := app.ReadText(Path())
	if !strings.Contains(text, "130.255.77.28 ntc.party") {
		t.Error("enabled preset lost in the replace")
	}
	if !strings.Contains(text, "9.9.9.9 my.example.com") {
		t.Error("carried-over user line lost in the replace")
	}
	if got := Status().GeoHide; got != "us" {
		t.Errorf("Status().GeoHide = %q, want us", got)
	}
	if got := baseSrc(); got != "us" {
		t.Errorf("baseSrc = %q, want us", got)
	}
}

// A manual replace of the file must switch the daily refresh off, exactly like
// the router's tick does when the current list no longer matches the auto state.
func TestAutoTickManualReplaceTurnsOff(t *testing.T) {
	needBase(t)
	if err := FileSet(fakeList("eu")); err != nil {
		t.Fatal(err)
	}
	if _, err := SetAuto(true); err != nil {
		t.Fatal(err)
	}
	if err := FileSet(defaultHosts); err != nil {
		t.Fatal(err)
	}
	AutoTick(context.Background())
	if _, ok := autoGet(); ok {
		t.Error("auto-update stayed on after a manual replace")
	}
}

func TestDue(t *testing.T) {
	needBase(t)
	at := time.Date(2026, 12, 2, 4, 30, 0, 0, time.Local)
	autoPut(autoState{Src: "eu", Min: 30})
	if !Due(at) {
		t.Error("not due at 04:30 with min=30")
	}
	if Due(at.Add(time.Minute)) {
		t.Error("due again a minute later")
	}
	if Due(at.Add(time.Hour)) {
		t.Error("due at 05:30")
	}
	autoPut(autoState{Src: "eu", Min: 30, Last: at.Unix()})
	if Due(at) {
		t.Error("due twice the same day")
	}
	if !Due(at.Add(24 * time.Hour)) {
		t.Error("not due the next day")
	}
	autoClear()
	if Due(at) {
		t.Error("due with auto-update off")
	}
}
