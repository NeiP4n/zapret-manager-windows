package routing

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

func groupFixture() (VPNRuleExpectation, VPNRuleExpectation) {
	before := VPNRuleExpectation{
		Buckets: VPNBuckets{VPN: "YouTube.com\nC:\\Apps\\GAME.EXE\ngame.exe\ndiscord.com\ngooglevideo.com", Direct: "ytimg.com\nkeep.example", Zapret: "youtube.com"},
		Off:     VPNBuckets{VPN: "game.exe\ngooglevideo.com", Direct: "ytimg.com"},
	}
	after := before
	after.Buckets.VPN = "C:\\Apps\\GAME.EXE\ngame.exe\ndiscord.com"
	after.Off.VPN = "game.exe"
	return before, after
}
func TestExactGroupDeletePreservesMixedOffAliases(t *testing.T) {
	before, after := groupFixture()
	if err := validateExactGroupDelete(before, after); err != nil {
		t.Fatal(err)
	}
	ordinary := validateBucketsOff(after.Buckets, after.Off)
	if ordinary == after.Off {
		t.Fatal("baseline no longer reproduces unrelated alias expansion")
	}
	if after.Off.VPN != "game.exe" || after.Buckets.Direct != before.Buckets.Direct || after.Off.Direct != before.Off.Direct {
		t.Fatal("fixture changed unrelated rows")
	}
}
func TestExactGroupDeleteRejectsChangesOtherThanOrderedRemoval(t *testing.T) {
	before, after := groupFixture()
	for _, tc := range []struct {
		name string
		edit func(*VPNRuleExpectation)
	}{
		{"insertion", func(x *VPNRuleExpectation) { x.Buckets.VPN += "\nnew.example" }},
		{"reorder", func(x *VPNRuleExpectation) { x.Buckets.VPN = "discord.com\ngame.exe\nC:\\Apps\\GAME.EXE" }},
		{"cross-route", func(x *VPNRuleExpectation) { x.Buckets.Direct += "\ndiscord.com" }},
		{"expanded unrelated off", func(x *VPNRuleExpectation) { x.Off.VPN = "C:\\Apps\\GAME.EXE\ngame.exe" }},
		{"enabled unrelated off", func(x *VPNRuleExpectation) { x.Off.VPN = "" }},
		{"invalid process", func(x *VPNRuleExpectation) { x.Buckets.VPN += "\nfoo,bar.exe" }},
		{"unknown off", func(x *VPNRuleExpectation) { x.Off.VPN += "\nabsent.exe" }},
		{"off spelling", func(x *VPNRuleExpectation) { x.Off.VPN = "GAME.EXE" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := after
			tc.edit(&candidate)
			if err := validateExactGroupDelete(before, candidate); err == nil {
				t.Fatal("accepted unsafe edit")
			}
		})
	}
	if err := validateExactGroupDelete(before, before); err == nil {
		t.Fatal("accepted no-op")
	}
}
func TestGroupEditBoundReceiptAndExactUndo(t *testing.T) {
	before, after := groupFixture()
	current := before
	now := time.Unix(1000, 0)
	var events []string
	saved := map[string]VPNRuleExpectation{}
	success := map[string]bool{}
	store := groupReceiptStore{entries: map[string]groupReceipt{}}
	restoreFails := false
	ops := groupEditOps{
		now:  func() time.Time { return now },
		load: func() (VPNRuleExpectation, error) { events = append(events, "load"); return current, nil },
		backup: func(x VPNRuleExpectation) (string, error) {
			events = append(events, "backup")
			id := string(rune('a' + len(saved)))
			saved[id] = x
			return id, nil
		},
		verifyBackup: func(file string, x VPNRuleExpectation) error {
			events = append(events, "verify")
			if restoreFails || saved[file] != x {
				return errors.New("backup mismatch")
			}
			return nil
		},
		apply: func(_ context.Context, expected, target VPNRuleExpectation) error {
			events = append(events, "apply")
			if current != expected {
				return errors.New("CAS")
			}
			current = target
			return nil
		},
		succeeded: func(id string) bool { return success[id] },
	}
	run := func(kind, id, job string, expected *VPNRuleExpectation, target VPNRuleExpectation) error {
		return runGroupEdit(context.Background(), &store, ops, kind, id, job, expected, target)
	}
	if err := run(GroupRulesDelete, "", "delete-job", &before, after); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(events, []string{"load", "backup", "apply", "load"}) || current != after {
		t.Fatal(events, current)
	}
	events = nil
	if err := run(GroupRulesRestore, "delete-job", "restore", &after, before); err == nil {
		t.Fatal("restored before terminal success")
	}
	if len(events) != 0 {
		t.Fatal("early restore mutated", events)
	}
	success["delete-job"] = true
	forged := before
	forged.Buckets.VPN += "\nnew.example"
	for _, tc := range []struct {
		id             string
		expect, target VPNRuleExpectation
	}{
		{"wrong-token", after, before}, {"delete-job", after, forged}, {"delete-job", before, before},
	} {
		if err := run(GroupRulesRestore, tc.id, "restore", &tc.expect, tc.target); err == nil {
			t.Fatal("forged restore accepted")
		}
	}
	if len(events) != 0 {
		t.Fatal("forged restore mutated", events)
	}
	current.Buckets.Direct += "\nchanged.example"
	if err := run(GroupRulesRestore, "delete-job", "restore", &after, before); err == nil {
		t.Fatal("stale restore accepted")
	}
	if !reflect.DeepEqual(events, []string{"load"}) {
		t.Fatal(events)
	}
	current = after
	events = nil
	restoreFails = true
	if err := run(GroupRulesRestore, "delete-job", "restore", &after, before); err == nil {
		t.Fatal("missing backup accepted")
	}
	if !reflect.DeepEqual(events, []string{"load", "verify"}) {
		t.Fatal(events)
	}
	restoreFails = false
	events = nil
	if err := run(GroupRulesRestore, "delete-job", "restore", &after, before); err != nil {
		t.Fatal(err)
	}
	if current != before || !reflect.DeepEqual(events, []string{"load", "verify", "backup", "apply", "load"}) {
		t.Fatal(events, current)
	}
	if _, ok := store.get("delete-job", now); ok {
		t.Fatal("receipt replay not consumed")
	}
	events = nil
	if err := run(GroupRulesRestore, "delete-job", "restore", &after, before); err == nil || len(events) != 0 {
		t.Fatal("replayed receipt accepted", events)
	}
}
func TestGroupEditStaleBackupFailureAndReadbackDoNotIssueReceipt(t *testing.T) {
	before, after := groupFixture()
	for _, mode := range []string{"stale", "backup", "apply", "readback"} {
		t.Run(mode, func(t *testing.T) {
			current := before
			now := time.Now()
			store := groupReceiptStore{entries: map[string]groupReceipt{}}
			if mode == "stale" {
				current.Buckets.Direct += "\nnew.example"
			}
			backups, applies := 0, 0
			ops := groupEditOps{
				now:  func() time.Time { return now },
				load: func() (VPNRuleExpectation, error) { return current, nil },
				backup: func(VPNRuleExpectation) (string, error) {
					backups++
					if mode == "backup" {
						return "", errors.New("fail")
					}
					return "file", nil
				},
				apply: func(context.Context, VPNRuleExpectation, VPNRuleExpectation) error {
					applies++
					if mode == "apply" {
						return errors.New("fail")
					}
					return nil
				},
			}
			if err := runGroupEdit(context.Background(), &store, ops, GroupRulesDelete, "", "failed-job", &before, after); err == nil {
				t.Fatal("failed transaction succeeded")
			}
			if _, ok := store.get("failed-job", now); ok {
				t.Fatal("failed receipt returned")
			}
			if mode == "stale" && (backups != 0 || applies != 0) || mode == "backup" && applies != 0 {
				t.Fatalf("side effects backups=%d apply=%d", backups, applies)
			}
		})
	}
}
func TestGroupReceiptExpiryAndBound(t *testing.T) {
	before, after := groupFixture()
	now := time.Unix(1000, 0)
	store := groupReceiptStore{entries: map[string]groupReceipt{}}
	for i := 0; i < groupReceiptLimit+4; i++ {
		store.put(string(rune('a'+i)), groupReceipt{before: before, after: after, expires: now.Add(time.Minute + time.Duration(i)*time.Second)}, now)
	}
	if len(store.entries) != groupReceiptLimit {
		t.Fatal(len(store.entries))
	}
	if _, ok := store.get("a", now); ok {
		t.Fatal("oldest not evicted")
	}
	if _, ok := store.get("t", now.Add(time.Hour)); ok {
		t.Fatal("expired receipt accepted")
	}
}
func TestGroupBackupVerifiesExactRoutingSnapshot(t *testing.T) {
	old := app.Base
	app.Base = t.TempDir()
	t.Cleanup(func() { app.Base = old })
	before, after := groupFixture()
	c := Config{}
	c.VPN.Buckets = before.Buckets
	c.VPN.BucketsOff = before.Off
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	file := app.P("state", "routing.json")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := app.AutoBackupInfo("synthetic group fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyGroupBackup(info.File, before); err != nil {
		t.Fatal(err)
	}
	if err := verifyGroupBackup(info.File, after); err == nil {
		t.Fatal("wrong snapshot accepted")
	}
}
