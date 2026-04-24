package middleware

import (
	"log/slog"
	"net/http"
	"time"
)

// Logging emits a structured JSON log line for every request.
func Logging(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}

			next.ServeHTTP(sw, r)

			logger.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", sw.code,
				"duration_ms", time.Since(start).Milliseconds(),
				"client_id", ClientIDFromContext(r.Context()),
				"request_id", r.Header.Get("X-Request-Id"),
				"remote_addr", r.RemoteAddr,
			)
		})
	}
}
