package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/darrstudios/boxbound/internal/api"
	"github.com/darrstudios/boxbound/internal/auth"
	"github.com/darrstudios/boxbound/internal/config"
	"github.com/darrstudios/boxbound/internal/db"
	"github.com/darrstudios/boxbound/internal/engine"
	"github.com/darrstudios/boxbound/internal/middleware"
	"github.com/darrstudios/boxbound/web"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	logLevel := new(slog.LevelVar)
	switch cfg.LogLevel {
	case "debug":
		logLevel.Set(slog.LevelDebug)
	case "warn":
		logLevel.Set(slog.LevelWarn)
	case "error":
		logLevel.Set(slog.LevelError)
	default:
		logLevel.Set(slog.LevelInfo)
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel})))

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), 20*time.Second)
	store, err := db.Open(startupCtx, cfg.DatabaseURL)
	if err != nil {
		cancelStartup()
		slog.Error("connect to required PostgreSQL database", "error", err)
		os.Exit(1)
	}
	if err := store.Migrate(startupCtx); err != nil {
		cancelStartup()
		_ = store.Close()
		slog.Error("apply database migrations", "error", err)
		os.Exit(1)
	}
	if err := store.SeedLevels(startupCtx, engine.Levels); err != nil {
		cancelStartup()
		_ = store.Close()
		slog.Error("seed levels", "error", err)
		os.Exit(1)
	}
	verifier, err := auth.NewFirebaseVerifier(startupCtx, cfg.FirebaseProject)
	cancelStartup()
	if err != nil {
		_ = store.Close()
		slog.Error("initialize Firebase token verification", "error", err)
		os.Exit(1)
	}
	defer func() { _ = store.Close() }()

	mux := http.NewServeMux()
	api.NewServer(store, verifier).RegisterRoutes(mux)
	mux.Handle("/", web.Handler())
	handler := middleware.RequestLogger(middleware.SecurityHeaders(
		middleware.CORS(cfg.AllowedOrigins,
			middleware.RateLimit(600, time.Minute, mux),
		),
	))
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	serverErrors := make(chan error, 1)
	go func() {
		slog.Info("BOXBOUND Go API starting", "port", cfg.Port, "environment", cfg.Environment)
		serverErrors <- server.ListenAndServe()
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			slog.Error("HTTP server failed", "error", err)
			os.Exit(1)
		}
	case <-stop:
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			slog.Error("graceful shutdown failed", "error", err)
			_ = server.Close()
		}
	}
}
