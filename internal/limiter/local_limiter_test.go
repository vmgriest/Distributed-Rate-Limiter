package limiter_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vmgriest/rate-limiter/internal/limiter"
)

func TestLocalLimiter_AllowsUpToBurst(t *testing.T) {
	l := limiter.NewLocal(5, 1.0) // 5-token burst, 1 token/s refill
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		res, err := l.Allow(ctx, "client-a")
		require.NoError(t, err)
		assert.Truef(t, res.Allowed, "request %d should be allowed", i+1)
		assert.Equal(t, int64(5), res.Limit)
	}
}

func TestLocalLimiter_DeniesAfterBurst(t *testing.T) {
	l := limiter.NewLocal(2, 1.0)
	ctx := context.Background()

	l.Allow(ctx, "client-b") //nolint:errcheck
	l.Allow(ctx, "client-b") //nolint:errcheck

	res, err := l.Allow(ctx, "client-b")
	require.NoError(t, err)
	assert.False(t, res.Allowed, "bucket should be empty after burst")
	assert.Equal(t, int64(0), res.Remaining)
	assert.Positive(t, res.RetryAfter, "must include a non-zero retry delay")
}

func TestLocalLimiter_RefillsOverTime(t *testing.T) {
	l := limiter.NewLocal(1, 20.0) // 20 tokens/s → 1 token in 50 ms
	ctx := context.Background()

	res, err := l.Allow(ctx, "client-c")
	require.NoError(t, err)
	assert.True(t, res.Allowed)

	res, err = l.Allow(ctx, "client-c")
	require.NoError(t, err)
	assert.False(t, res.Allowed, "bucket should be empty immediately after exhaustion")

	time.Sleep(100 * time.Millisecond) // wait for at least 1 new token

	res, err = l.Allow(ctx, "client-c")
	require.NoError(t, err)
	assert.True(t, res.Allowed, "bucket should have refilled after waiting")
}

func TestLocalLimiter_IsolatesClients(t *testing.T) {
	l := limiter.NewLocal(1, 1.0)
	ctx := context.Background()

	l.Allow(ctx, "client-x") //nolint:errcheck – exhaust client-x

	res, err := l.Allow(ctx, "client-y") // client-y is independent
	require.NoError(t, err)
	assert.True(t, res.Allowed, "client-y should have its own full bucket")
}

func TestLocalLimiter_RemainingDecrementsCorrectly(t *testing.T) {
	l := limiter.NewLocal(3, 1.0)
	ctx := context.Background()

	for want := int64(2); want >= 0; want-- {
		res, err := l.Allow(ctx, "client-d")
		require.NoError(t, err)
		assert.True(t, res.Allowed)
		assert.Equal(t, want, res.Remaining)
	}
}
