package limiter

import (
	"context"
	"math"
	"sync"
	"time"
)

type bucket struct {
	mu         sync.Mutex
	tokens     float64
	lastRefill time.Time
}

// LocalLimiter is an in-process token bucket used as a fallback when Redis is
// unavailable.  It does not coordinate across multiple service replicas.
type LocalLimiter struct {
	mu         sync.RWMutex
	buckets    map[string]*bucket
	maxTokens  float64
	refillRate float64
}

// NewLocal creates a LocalLimiter.
func NewLocal(maxTokens int64, refillRate float64) *LocalLimiter {
	return &LocalLimiter{
		buckets:    make(map[string]*bucket),
		maxTokens:  float64(maxTokens),
		refillRate: refillRate,
	}
}

// Allow implements Limiter.
func (ll *LocalLimiter) Allow(_ context.Context, key string) (*Result, error) {
	b := ll.getOrCreate(key)

	b.mu.Lock()
	defer b.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(b.lastRefill).Seconds()
	b.tokens = math.Min(ll.maxTokens, b.tokens+elapsed*ll.refillRate)
	b.lastRefill = now

	if b.tokens >= 1 {
		b.tokens--
		return &Result{
			Allowed:   true,
			Remaining: int64(b.tokens),
			Limit:     int64(ll.maxTokens),
		}, nil
	}

	deficit := 1.0 - b.tokens
	retryAfter := time.Duration(deficit/ll.refillRate*1000) * time.Millisecond
	return &Result{
		Allowed:    false,
		Remaining:  0,
		RetryAfter: retryAfter,
		Limit:      int64(ll.maxTokens),
	}, nil
}

func (ll *LocalLimiter) getOrCreate(key string) *bucket {
	ll.mu.RLock()
	b, ok := ll.buckets[key]
	ll.mu.RUnlock()
	if ok {
		return b
	}

	ll.mu.Lock()
	defer ll.mu.Unlock()
	if b, ok = ll.buckets[key]; ok {
		return b
	}
	b = &bucket{tokens: ll.maxTokens, lastRefill: time.Now()}
	ll.buckets[key] = b
	return b
}
