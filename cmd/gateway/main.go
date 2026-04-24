package main

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"

	"github.com/vmgriest/rate-limiter/internal/config"
	"github.com/vmgriest/rate-limiter/internal/limiter"
	"github.com/vmgriest/rate-limiter/internal/middleware"
)

func main() {
	cfg := config.Load()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	rdb := redis.NewClient(&redis.Options{
		Addr:         cfg.RedisAddr,
		Password:     cfg.RedisPassword,
		DialTimeout:  2 * time.Second,
		ReadTimeout:  500 * time.Millisecond,
		WriteTimeout: 500 * time.Millisecond,
		PoolSize:     20,
		MinIdleConns: 5,
	})
	defer rdb.Close()

	pingCtx, pingCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer pingCancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		logger.Warn("Redis unavailable at startup – will use local fallback", "error", err)
	} else {
		logger.Info("Redis connected", "addr", cfg.RedisAddr)
	}

	primary := limiter.NewRedis(rdb, cfg.MaxTokens, cfg.RefillRate)
	fallback := limiter.NewLocal(cfg.MaxTokens, cfg.RefillRate)

	r := chi.NewRouter()
	r.Use(chimw.RealIP)
	r.Use(chimw.RequestID)
	r.Use(middleware.Metrics)
	r.Use(middleware.Logging(logger))
	r.Use(chimw.Recoverer)

	// Health and metrics endpoints are never rate-limited.
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})
	r.Handle("/metrics", promhttp.Handler())

	// All other routes go through the rate limiter.
	r.Group(func(r chi.Router) {
		r.Use(middleware.RateLimit(primary, fallback, logger))
		r.HandleFunc("/*", buildHandler(cfg, logger))
	})

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.Info("gateway starting",
			"addr", srv.Addr,
			"max_tokens", cfg.MaxTokens,
			"refill_rate_per_sec", cfg.RefillRate,
			"backend", cfg.BackendURL,
		)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit

	logger.Info("shutting down gracefully...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown error", "error", err)
	}
	logger.Info("server stopped")
}

// buildHandler returns a reverse proxy when BACKEND_URL is set, otherwise a
// simple echo handler useful for local development and testing.
func buildHandler(cfg *config.Config, logger *slog.Logger) http.HandlerFunc {
	if cfg.BackendURL == "" {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			clientID := middleware.ClientIDFromContext(r.Context())
			w.Write([]byte(`{"message":"rate limit passed","client":"` + clientID + `","path":"` + r.URL.Path + `"}`))
		}
	}

	target, err := url.Parse(cfg.BackendURL)
	if err != nil {
		logger.Error("invalid BACKEND_URL", "url", cfg.BackendURL, "error", err)
		os.Exit(1)
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		logger.Error("proxy error", "error", err, "path", r.URL.Path)
		http.Error(w, `{"error":"bad gateway"}`, http.StatusBadGateway)
	}

	return proxy.ServeHTTP
}
