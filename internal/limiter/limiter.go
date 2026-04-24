package limiter

import (
	"context"
	"time"
)

// Result is the outcome of a single rate-limit check.
type Result struct {
	Allowed    bool
	Remaining  int64
	RetryAfter time.Duration
	Limit      int64
}

// Limiter decides whether a keyed request should proceed.
type Limiter interface {
	Allow(ctx context.Context, key string) (*Result, error)
}
