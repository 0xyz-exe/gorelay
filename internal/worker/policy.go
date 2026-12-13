package worker

import (
	"math"
	"time"
)

// RetryDelay uses capped exponential backoff with caller-provided jitter in [0,1).
func RetryDelay(attempt int, base, max time.Duration, jitter float64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if jitter < 0 {
		jitter = 0
	}
	if jitter >= 1 {
		jitter = math.Nextafter(1, 0)
	}
	if base <= 0 || max <= 0 {
		return 0
	}
	factor := math.Pow(2, float64(attempt-1))
	capFactor := float64(max) / float64(base)
	if factor >= capFactor {
		return max
	}
	d := time.Duration(float64(base) * factor)
	d = time.Duration(float64(d) * (0.5 + jitter))
	if d > max {
		return max
	}
	return d
}

func retryable(status int, transportErr error) bool {
	return transportErr != nil || status == 408 || status == 425 || status == 429 || status >= 500
}
