package osx

import (
	"errors"
	"reflect"
	"testing"
)

func TestApplyAppIconChoiceContract(t *testing.T) {
	failure := errors.New("injected failure")
	for _, tc := range []struct {
		name, fail string
		want       []string
	}{
		{"success", "", []string{"prepare:classic", "prepare:blue", "shortcut:blue", "persist:blue"}},
		{"prepare failure", "prepare:blue", []string{"prepare:classic", "prepare:blue"}},
		{"shortcut failure", "shortcut:blue", []string{"prepare:classic", "prepare:blue", "shortcut:blue"}},
		{"settings failure rolls back", "persist:blue", []string{"prepare:classic", "prepare:blue", "shortcut:blue", "persist:blue", "shortcut:classic"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			step := func(s string) error {
				calls = append(calls, s)
				if s == tc.fail {
					return failure
				}
				return nil
			}
			err := applyAppIconChoice("classic", "blue",
				func(id string) (string, error) { return id, step("prepare:" + id) },
				func(id string) error { return step("shortcut:" + id) },
				func(id string) error { return step("persist:" + id) })
			if !reflect.DeepEqual(calls, tc.want) || (tc.fail == "" && err != nil) || (tc.fail != "" && !errors.Is(err, failure)) {
				t.Fatalf("calls=%v err=%v; want %v", calls, err, tc.want)
			}
		})
	}
}

func TestApplyAppIconChoiceRollbackError(t *testing.T) {
	saveErr, rollbackErr := errors.New("save"), errors.New("rollback")
	err := applyAppIconChoice("classic", "graphite", func(id string) (string, error) { return id, nil },
		func(id string) error {
			if id == "classic" {
				return rollbackErr
			}
			return nil
		},
		func(string) error { return saveErr })
	if !errors.Is(err, saveErr) || !errors.Is(err, rollbackErr) {
		t.Fatalf("missing rollback diagnostic: %v", err)
	}
}
