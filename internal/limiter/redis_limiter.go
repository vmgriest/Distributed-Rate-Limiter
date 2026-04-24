package limiter

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed token_bucket.lua
var tokenBucketLua string

// RedisLimiter is a distributed token-bucket rate limiter.
// A Lua script runs atomically on Redis, preventing race conditions across
// multiple gateway replicas.
type RedisLimiter struct {
	rdb        redis.Cmdable
	script     *redis.Script
	maxTokens  int64
	refillRate float64
}

// NewRedis creates a RedisLimiter.
//   - maxTokens:  bucket capacity (also the per-burst limit)
//   - refillRate: tokens added per second
func NewRedis(rdb redis.Cmdable, maxTokens int64, refillRate float64) *RedisLimiter {
	return &RedisLimiter{
		rdb:        rdb,
		script:     redis.NewScript(tokenBucketLua),
		maxTokens:  maxTokens,
		refillRate: refillRate,
	}
}

// Allow implements Limiter.
func (rl *RedisLimiter) Allow(ctx context.Context, key string) (*Result, error) {
	nowMs := time.Now().UnixMilli()

	vals, err := rl.script.Run(ctx, rl.rdb,
		[]string{key},
		rl.maxTokens,
		rl.refillRate,
		nowMs,
		1, // cost per request
	).Slice()
	if err != nil {
		return nil, fmt.Errorf("token bucket script: %w", err)
	}

	allowed := vals[0].(int64) == 1
	remaining := vals[1].(int64)
	retryAfterMs := vals[2].(int64)

	return &Result{
		Allowed:    allowed,
		Remaining:  remaining,
		RetryAfter: time.Duration(retryAfterMs) * time.Millisecond,
		Limit:      rl.maxTokens,
	}, nil
}
