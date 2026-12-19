package astra

import (
	"context"
	"errors"
	"testing"
)

func TestASTRACheck(t *testing.T) {
	for i := 0; i < 3; i++ {
		if err := Check(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}
func TestASTRACancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Check(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
}
