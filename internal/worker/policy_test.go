package worker

import (
	"testing"
	"time"
)

func TestRetryDelayExponentialCappedAndJittered(t *testing.T) {
	base, max := time.Second, 10*time.Second
	if got := RetryDelay(1, base, max, 0); got != 500*time.Millisecond {
		t.Fatalf("first delay=%s", got)
	}
	if got := RetryDelay(2, base, max, .5); got != 2*time.Second {
		t.Fatalf("second delay=%s", got)
	}
	if got := RetryDelay(20, base, max, .5); got != max {
		t.Fatalf("capped delay=%s", got)
	}
}
func TestRetryDelayHandlesDurationOverflowAndInvalidCaps(t *testing.T) {
	max := time.Duration(1<<63 - 1)
	if got := RetryDelay(200, max, max, .9); got != max {
		t.Fatalf("overflow delay=%d want=%d", got, max)
	}
	if got := RetryDelay(2, time.Second, 0, .5); got != 0 {
		t.Fatalf("nonpositive cap delay=%d", got)
	}
}
func TestRetryableStatuses(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   bool
	}{{200, false}, {301, false}, {400, false}, {408, true}, {425, true}, {429, true}, {500, true}} {
		if got := retryable(tc.status, nil); got != tc.want {
			t.Errorf("status %d retryable=%v", tc.status, got)
		}
	}
}
