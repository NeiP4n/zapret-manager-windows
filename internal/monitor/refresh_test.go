package monitor

import (
	"strings"
	"testing"
	"time"
)

func TestRefreshRecoversLastSnapshot(t *testing.T) {
	old, at := state.snapshot, state.at
	t.Cleanup(func() { state.snapshot = old; state.at = at })
	state.snapshot = Snapshot{Rows: []Row{{Name: "old"}}, Updated: 12, Loading: true}
	refresh(func() []Row { panic("private-fixture") })
	got := Read()
	if got.Loading || got.Updated != 12 || len(got.Rows) != 1 || got.Rows[0].Name != "old" || got.Error == "" || strings.Contains(got.Error, "private-fixture") || time.Since(state.at) > time.Second {
		t.Fatalf("failed refresh lost state: %+v", got)
	}
	refresh(func() []Row { return []Row{{Name: "new"}} })
	got = Read()
	if got.Loading || got.Updated <= 12 || len(got.Rows) != 1 || got.Rows[0].Name != "new" || got.Error != "" {
		t.Fatalf("did not recover: %+v", got)
	}
}
