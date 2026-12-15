package doh

import (
	"strings"
	"testing"
	"time"
)

// A listener that cannot be restarted must not starve the configured
// failover path, even when the current upstream answers a direct probe.
func TestWatchFailedProxyRestartFallback(t *testing.T) {
	for _, tc := range []struct {
		name                               string
		failover, direct, backupOK         bool
		wantMode, wantActive, wantAttempts string
		wantDirects, wantFails             int
	}{
		{"backup", true, false, true, "backup", "google", "cloudflare,cloudflare,google", 0, 0},
		{"direct-opt-in", true, true, false, "direct", "", "cloudflare,cloudflare", 1, 0},
		{"no-plain-dns", true, false, false, "normal", "", "cloudflare,cloudflare", 0, 2},
		{"direct-without-backups", false, true, true, "direct", "", "cloudflare,cloudflare", 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetDoH(Config{Mode: "proxy", Provider: "cloudflare", Enabled: true,
				Failover: tc.failover, Direct: tc.direct, Chain: []string{"google"}})
			f := &foFakes{probe: map[string]bool{"cloudflare": true, "google": tc.backupOK}}
			fakeWatch(t, f)
			proxyUpFn = func() bool { return false }
			applyFn = func(ref string) bool {
				f.applied = append(f.applied, ref)
				return ref == "google" && tc.backupOK
			}
			now := time.Now()
			watchFailoverAt(now)
			if st := loadState(); st.Fails != 1 || st.Mode != "normal" || f.directs != 0 || len(f.applied) != 1 {
				t.Fatalf("first failed restart: state=%+v attempts=%v directs=%d", st, f.applied, f.directs)
			}
			watchFailoverAt(now.Add(time.Minute))
			st := loadState()
			if st.Mode != tc.wantMode || st.Active != tc.wantActive || st.Fails != tc.wantFails ||
				f.directs != tc.wantDirects || strings.Join(f.applied, ",") != tc.wantAttempts {
				t.Fatalf("second failed restart: state=%+v attempts=%v directs=%d", st, f.applied, f.directs)
			}
		})
	}
}

func TestWatchSuccessfulProxyRestartDoesNotFallback(t *testing.T) {
	resetDoH(Config{Mode: "proxy", Provider: "cloudflare", Enabled: true,
		Failover: true, Direct: true, Chain: []string{"google"}})
	saveState(foState{Mode: "normal", Fails: 1, LFail: 2})
	f := &foFakes{probe: map[string]bool{"google": true}}
	fakeWatch(t, f)
	proxyUpFn = func() bool { return false }
	watchFailoverAt(time.Now())
	st := loadState()
	if st.Mode != "normal" || st.Fails != 0 || st.LFail != 0 || f.directs != 0 ||
		strings.Join(f.applied, ",") != "cloudflare" {
		t.Fatalf("successful restart: state=%+v attempts=%v directs=%d", st, f.applied, f.directs)
	}
}
