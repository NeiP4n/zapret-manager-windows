package zapret

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSplitStrategyArgsKeepsQuotedPath(t *testing.T) {
	got := splitStrategyArgs(`--filter-tcp=443 --hostlist="C:\Program Files\zm\list.txt" --new`)
	if len(got) != 3 || got[1] != `--hostlist=C:\Program Files\zm\list.txt` {
		t.Fatalf("got %q", got)
	}
}

func TestParseAutobestTimesStrict(t *testing.T) {
	for _, bad := range []string{"4:30", "04:30x", "04:30:00", "+4:30", "24:00"} {
		if _, err := ParseAutobestTimes(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestAutobestDueCatchUpWindow(t *testing.T) {
	mon := time.Date(2026, 12, 14, 4, 44, 0, 0, time.Local)
	if !AutobestDue(mon, []string{"04:30"}, 0, nil, time.Time{}) {
		t.Fatal("catch-up within 15m not due")
	}
	if AutobestDue(mon.Add(time.Minute), []string{"04:30"}, 0, nil, time.Time{}) {
		t.Fatal("due after catch-up window")
	}
	ran := time.Date(2026, 12, 14, 4, 35, 0, 0, time.Local)
	if AutobestDue(mon, []string{"04:30"}, 0, nil, ran) {
		t.Fatal("repeat after run in window")
	}
}

func TestValidateZapretZipRequiresWinws(t *testing.T) {
	p := filepath.Join(t.TempDir(), "z.zip")
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("zapret-v1/files/fake/x.bin")
	w.Write([]byte("x"))
	zw.Close()
	f.Close()
	if err := validateZapretZip(p); err == nil {
		t.Fatal("archive without winws accepted")
	}
	f, _ = os.Create(p)
	zw = zip.NewWriter(f)
	w, _ = zw.Create("zapret-v1/binaries/windows-x86_64/winws.exe")
	w.Write([]byte("MZ"))
	zw.Close()
	f.Close()
	if err := validateZapretZip(p); err != nil {
		t.Fatal(err)
	}
}
