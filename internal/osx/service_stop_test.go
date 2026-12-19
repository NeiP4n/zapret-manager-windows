package osx

import (
	"errors"
	"testing"
)

func TestStopServiceChecked(t *testing.T) {
	const stopped, pending, running uint32 = 1, 3, 4
	boom := errors.New("SCM error")
	type result struct {
		state uint32
		err   error
	}
	cases := []struct {
		name      string
		queries   []result
		request   result
		wantCalls int
		wantErr   bool
		cause     error
	}{
		{"already stopped", []result{{stopped, nil}}, result{}, 0, false, nil},
		{"pending then stopped", []result{{pending, nil}, {stopped, nil}}, result{}, 0, false, nil},
		{"running then stopped", []result{{running, nil}, {pending, nil}, {stopped, nil}}, result{pending, nil}, 1, false, nil},
		{"timeout", []result{{running, nil}, {pending, nil}, {pending, nil}}, result{pending, nil}, 1, true, nil},
		{"initial query failure", []result{{0, boom}}, result{}, 0, true, boom},
		{"query failure during stop", []result{{running, nil}, {0, boom}}, result{pending, nil}, 1, true, boom},
		{"control failure", []result{{running, nil}, {running, nil}}, result{0, boom}, 1, true, boom},
		{"concurrent stop", []result{{running, nil}, {stopped, nil}}, result{0, boom}, 1, false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, calls := 0, 0
			query := func() (uint32, error) {
				if q >= len(tc.queries) {
					t.Fatal("unexpected query")
				}
				v := tc.queries[q]
				q++
				return v.state, v.err
			}
			request := func() (uint32, error) { calls++; return tc.request.state, tc.request.err }
			err := stopServiceChecked(query, request, stopped, pending, 2, func() {})
			if (err != nil) != tc.wantErr || calls != tc.wantCalls || (tc.cause != nil && !errors.Is(err, tc.cause)) {
				t.Fatalf("err=%v stop calls=%d", err, calls)
			}
		})
	}
}
