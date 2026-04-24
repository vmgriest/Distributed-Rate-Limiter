package middleware_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vmgriest/rate-limiter/internal/limiter"
	"github.com/vmgriest/rate-limiter/internal/middleware"
)

// mockLimiter lets tests inject arbitrary Allow() outcomes.
type mockLimiter struct {
	result *limiter.Result
	err    error
}

func (m *mockLimiter) Allow(_ context.Context, _ string) (*limiter.Result, error) {
	return m.result, m.err
}

func allowed(remaining int64) *mockLimiter {
	return &mockLimiter{result: &limiter.Result{Allowed: true, Remaining: remaining, Limit: 100}}
}

func denied(retryAfter time.Duration) *mockLimiter {
	return &mockLimiter{result: &limiter.Result{Allowed: false, Remaining: 0, RetryAfter: retryAfter, Limit: 100}}
}

func errLimiter() *mockLimiter {
	return &mockLimiter{err: errors.New("redis: connection refused")}
}

var silentLogger = slog.New(slog.NewTextHandler(io.Discard, nil))

func okHandler(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

func TestRateLimit_AllowsRequest(t *testing.T) {
	mw := middleware.RateLimit(allowed(99), nil, silentLogger)
	req := httptest.NewRequest(http.MethodGet, "/foo", nil)
	req.Header.Set("X-API-Key", "key-abc")
	rr := httptest.NewRecorder()

	mw(http.HandlerFunc(okHandler)).ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "100", rr.Header().Get("X-RateLimit-Limit"))
	assert.Equal(t, "99", rr.Header().Get("X-RateLimit-Remaining"))
	assert.Empty(t, rr.Header().Get("Retry-After"))
}

func TestRateLimit_DeniesRequest(t *testing.T) {
	mw := middleware.RateLimit(denied(3*time.Second), nil, silentLogger)
	req := httptest.NewRequest(http.MethodGet, "/bar", nil)
	rr := httptest.NewRecorder()

	mw(http.HandlerFunc(okHandler)).ServeHTTP(rr, req)

	assert.Equal(t, http.StatusTooManyRequests, rr.Code)
	assert.Equal(t, "3", rr.Header().Get("Retry-After"))
}

func TestRateLimit_FallsBackToLocalOnPrimaryError(t *testing.T) {
	mw := middleware.RateLimit(errLimiter(), allowed(50), silentLogger)
	req := httptest.NewRequest(http.MethodGet, "/baz", nil)
	rr := httptest.NewRecorder()

	mw(http.HandlerFunc(okHandler)).ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestRateLimit_FailsOpenWhenBothLimitersFail(t *testing.T) {
	mw := middleware.RateLimit(errLimiter(), errLimiter(), silentLogger)
	req := httptest.NewRequest(http.MethodGet, "/qux", nil)
	rr := httptest.NewRecorder()

	mw(http.HandlerFunc(okHandler)).ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code, "should fail open – never drop traffic silently")
}

func TestRateLimit_SetsClientIDInContext(t *testing.T) {
	mw := middleware.RateLimit(allowed(10), nil, silentLogger)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-API-Key", "my-key")
	rr := httptest.NewRecorder()

	var gotClientID string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotClientID = middleware.ClientIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	mw(inner).ServeHTTP(rr, req)

	require.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "apikey:my-key", gotClientID)
}

func TestRateLimit_ExtractsIPWhenNoAuthHeaders(t *testing.T) {
	mw := middleware.RateLimit(allowed(10), nil, silentLogger)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.168.1.42:54321"
	rr := httptest.NewRecorder()

	var gotClientID string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotClientID = middleware.ClientIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	mw(inner).ServeHTTP(rr, req)

	assert.Equal(t, "ip:192.168.1.42", gotClientID)
}
