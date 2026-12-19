package routing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// These tests run against a unique ZM_BASE and simulate processes even on Windows.
func releaseSafetyFixture(t *testing.T) {
	t.Helper()
	p1312Base(t)
	oldDev, oldConfig, oldSettings := app.Dev, Load(), app.S()
	oldDetect, oldPids, oldKill := detectForeign, strayPids, killPid
	oldSeal := sealRoutingPolicy
	app.Dev = true
	detectForeign = func() ForeignSnapshot { return ForeignSnapshot{} }
	strayPids = func() []int { return nil }
	killPid = func(int) { t.Error("unexpected real process kill") }
	t.Cleanup(func() {
		osx.ProcStop(procName)
		detectForeign, strayPids, killPid = oldDetect, oldPids, oldKill
		sealRoutingPolicy = oldSeal
		zapret.SetRoutingPolicyError(nil)
		_ = save(oldConfig)
		app.Update(func(s *app.Settings) { *s = oldSettings })
		app.Dev = oldDev
	})
	app.Update(func(s *app.Settings) {
		s.DirectAll, s.ZapretEnabled, s.Zapret2Enabled = false, false, false
	})
}

func TestCancelledRoutingApplyLeavesConfigUnchanged(t *testing.T) {
	releaseSafetyFixture(t)
	before := Config{Exclude: "old.example"}
	if err := save(before); err != nil {
		t.Fatal(err)
	}
	next := Load()
	next.Exclude = "new.example"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := apply(ctx, next, nil, true)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled apply returned %v; want context.Canceled", err)
	}
	if got := Load().Exclude; got != "old.example" {
		t.Errorf("cancelled apply saved %q; want old configuration", got)
	}
}

func TestCancelledRoutingRestartAfterPolicySealDoesNotLaunch(t *testing.T) {
	releaseSafetyFixture(t)
	c := Config{Version: "fixture"}
	c.Mixomo.Enabled = true
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(MixomoConf(), "mode: rule\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(zapret.ForeignExcludePath(), "invalid fixture\n"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old := sealRoutingPolicy
	sealRoutingPolicy = func(p zapret.RoutingPolicyFiles) error {
		err := old(p)
		cancel()
		return err
	}
	err := restartWithSnapshot(ForeignSnapshot{}, true, true, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("restart returned %v; want context.Canceled", err)
	}
	if osx.ProcRunning(procName) {
		t.Error("cancelled operation launched Mihomo")
	}
	if zapret.RoutingPolicyHealthy() {
		t.Error("cancelled partial publication opened routing policy gate")
	}
}

func TestListMetadataWriteFailureReturnsError(t *testing.T) {
	p133Base(t)
	old := Load()
	t.Cleanup(func() { _ = save(old) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "example.com\n")
	}))
	defer srv.Close()
	sec := Section{ID: "meta_failure", Name: "fixture", Enabled: true, Mode: "links", ListURLs: srv.URL}
	if err := save(Config{Sections: []Section{sec}, ListsAt: 123}); err != nil {
		t.Fatal(err)
	}
	// Block the metadata save by making the state directory a file
	// after the config is loaded... updateLists re-reads config, so
	// instead block via a directory at routing.json and restore the
	// saved bytes afterwards for cleanup.
	cfgPath := app.P("state", "routing.json")
	savedBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfgPath, 0700); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = os.Remove(cfgPath)
		_ = os.WriteFile(cfgPath, savedBytes, 0600)
	}()
	changed, err := updateLists(context.Background(), nil, false)
	if err == nil {
		t.Error("metadata write failure reported success")
	}
	_ = changed
}

func TestCatalogListWriteFailurePreservesPreviousPair(t *testing.T) {
	p133Base(t)
	old, oldItems := Load(), loadCatalogItems()
	t.Cleanup(func() { _ = save(old); _ = saveCatalogItems(oldItems) })
	for _, tc := range []struct{ name, body string }{
		{"type_switch", "192.0.2.0/24\n"},
		{"mixed_pair", "new.example\n192.0.2.0/24\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "release_fixture_" + tc.name
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			if err := saveCatalogItems([]ListItem{{ID: id, Title: "fixture", Domains: srv.URL, Source: "release_fixture"}}); err != nil {
				t.Fatal(err)
			}
			sec := Section{ID: "s1", Name: "fixture", Enabled: true, Mode: "links", Services: []string{id}}
			if err := save(Config{Sections: []Section{sec}, ListsAt: 123}); err != nil {
				t.Fatal(err)
			}
			if err := app.WriteText(listFile(id), "+.old.example\n"); err != nil {
				t.Fatal(err)
			}
			if err := app.WriteText(subnetFile(id), "198.51.100.0/24\n"); err != nil {
				t.Fatal(err)
			}
			// Block the subnet write: a directory where the file
			// belongs (unique atomic temp names defeated the old
			// fixed .zmtmp block).
			if err := os.Remove(subnetFile(id)); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(subnetFile(id), 0700); err != nil {
				t.Fatal(err)
			}
			defer os.Remove(subnetFile(id))
			changed, err := updateLists(context.Background(), nil, false)
			if err == nil {
				t.Error("list write failure reported success")
			}
			if changed {
				t.Error("failed pair replacement reported effective change")
			}
			if got := app.ReadText(listFile(id)); got != "+.old.example\n" {
				t.Errorf("old domain list lost: %q", got)
			}
			got := Load()
			if got.ListsAt != 123 || got.ListSrc[id] != "" {
				t.Errorf("failed pair replacement advanced metadata: %+v", got.ListSrc)
			}
		})
	}
}
