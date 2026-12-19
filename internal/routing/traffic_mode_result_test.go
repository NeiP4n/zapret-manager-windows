package routing

import (
	"errors"
	"strings"
	"testing"
)

func TestTrafficModeApplyFailureAfterSave(t *testing.T) {
	cause := errors.New("DNS: synthetic endpoint unavailable")
	if err := describeTrafficModeApply(nil); err != nil {
		t.Fatalf("success: %v", err)
	}
	err := describeTrafficModeApply(cause)
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "Режим сохранён") || !strings.Contains(err.Error(), "Применить полностью не удалось") {
		t.Fatalf("wrong result: %v", err)
	}
}
