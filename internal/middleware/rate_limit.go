package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/vmgriest/rate-limiter/internal/limiter"
)

type ctxKey string

const clientIDKey ctxKey = "client_id"

// ClientIDFromContext returns the client identifier stored by RateLimit middleware.
func ClientIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(clientIDKey).(string)
	return id
}

// RateLimit returns middleware that enforces per-client token-bucket limits.
//
// If primary returns an error (e.g. Redis is down) and fallback is non-nil,
// the request is evaluated against fallback instead.  When both fail the
// middleware fails open (allows the request) and logs the error.
func RateLimit(primary limiter.Limiter, fallback limiter.Limiter, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clientID := extractClientID(r)
			key := "ratelimit:" + clientID
			ctx := context.WithValue(r.Context(), clientIDKey, clientID)

			result, err := primary.Allow(r.Context(), key)
			if err != nil {
				logger.Warn("primary limiter unavailable, trying fallback",
					"error", err, "client", clientID)
				if fallback != nil {
					result, err = fallback.Allow(r.Context(), key)
				}
				if err != nil {
					logger.Error("all limiters failed, allowing request", "error", err)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", result.Limit))
			w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", result.Remaining))

			if !result.Allowed {
				retrySeconds := int(result.RetryAfter.Seconds() + 0.999) // ceil
				if retrySeconds < 1 {
					retrySeconds = 1
				}
				w.Header().Set("Retry-After", fmt.Sprintf("%d", retrySeconds))
				rateLimitDenied.Inc()
				http.Error(w, `{"error":"too many requests"}`, http.StatusTooManyRequests)
				return
			}

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// extractClientID resolves a stable, scoped identifier for the caller.
// Priority: X-API-Key header > Bearer token prefix > real IP address.
func extractClientID(r *http.Request) string {
	if key := r.Header.Get("X-API-Key"); key != "" {
		return "apikey:" + key
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		token := strings.TrimPrefix(auth, "Bearer ")
		if len(token) > 32 {
			token = token[:32]
		}
		return "bearer:" + token
	}
	return "ip:" + realIP(r)
}

func realIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.SplitN(xff, ",", 2)[0])
	}
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}
