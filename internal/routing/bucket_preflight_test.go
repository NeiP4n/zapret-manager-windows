package routing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestBucketDNSPreflightRejectsBeforeSaving(t *testing.T) {
	oldBase, oldKV, oldPrecheck := app.Base, kv, bucketDNSPrecheck
	app.Base = t.TempDir()
	kv = app.NewKV("routing")
	app.ReloadSettings()
	t.Cleanup(func() { app.Base = oldBase; kv = oldKV; bucketDNSPrecheck = oldPrecheck; app.ReloadSettings() })
	previous := Load()
	previous.VPN.Buckets.Direct = "one.example"
	if err := save(previous); err != nil {
		t.Fatal(err)
	}
	proposed := previous
	proposed.VPN.Buckets.Direct = "two.example"
	reject := errors.New("mock DNS unavailable")
	calls := 0
	bucketDNSPrecheck = func(_ context.Context, before, after Config) error {
		calls++
		if before.VPN.Buckets.Direct != "one.example" || after.VPN.Buckets.Direct != "two.example" {
			t.Fatal("preflight received incorrect versions")
		}
		if saved := Load().VPN.Buckets.Direct; saved != "one.example" {
			t.Fatalf("profile changed before check: %q", saved)
		}
		return reject
	}
	expected := &VPNRuleExpectation{Buckets: previous.VPN.Buckets, Off: previous.VPN.BucketsOff}
	if err := applyWithRuleExpectation(context.Background(), proposed, nil, expected, true); !errors.Is(err, reject) {
		t.Fatalf("wrong result: %v", err)
	}
	if calls != 1 || Load().VPN.Buckets.Direct != "one.example" {
		t.Fatal("failed preflight wrote the proposed routes")
	}
}
func TestBucketDNSPreflightNeedsSamePublishedTransport(t *testing.T) {
	a := []string{"source.example"}
	other := []string{"different.example"}
	published := ForeignSnapshot{Exes: []string{"test.exe"}, Endpoints: []string{"192.0.2.1"}}
	changed := published
	changed.Endpoints = []string{"192.0.2.2"}
	if !samePublishedBucketTransport(a, a, a, published, published) {
		t.Fatal("equal published transport not recognised")
	}
	if samePublishedBucketTransport(a, other, a, published, published) || samePublishedBucketTransport(a, a, other, published, published) || samePublishedBucketTransport(a, a, a, changed, published) {
		t.Fatal("accepted unverified transport")
	}
}

func TestBucketDNSPreflightRechecksProofAfterFailedLookup(t *testing.T) {
	failure := errors.New("mock lookup failure")
	for _, tc := range []struct {
		name                   string
		lookup                 error
		provesPrevious, reject bool
	}{
		{"same proof", failure, true, true},
		{"proof lost", failure, false, false},
		{"DNS succeeds", nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got := bucketDNSFailureBeforeSave(context.Background(), func() error { return tc.lookup }, func() bool { calls++; return tc.provesPrevious })
			if (got != nil) != tc.reject || (tc.lookup != nil && calls != 1) || (tc.lookup == nil && calls != 0) {
				t.Fatalf("guard=%v proof checks=%d", got, calls)
			}
		})
	}
	now := time.Now()
	if recentBucketPublication(time.Time{}, now) || recentBucketPublication(now.Add(time.Second), now) || recentBucketPublication(now.Add(-2*resolveCacheTTL-time.Second), now) || !recentBucketPublication(now.Add(-resolveCacheTTL), now) {
		t.Fatal("previous publication age must be bounded")
	}
}
