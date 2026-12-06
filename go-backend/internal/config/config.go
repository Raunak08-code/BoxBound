package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Environment     string
	Port            string
	DatabaseURL     string
	FirebaseProject string
	AllowedOrigins  []string
	LogLevel        string
}

func Load() (Config, error) {
	cfg := Config{
		Environment:     valueOr("APP_ENV", "development"),
		Port:            valueOr("PORT", "8080"),
		DatabaseURL:     strings.TrimSpace(os.Getenv("DATABASE_URL")),
		FirebaseProject: strings.TrimSpace(os.Getenv("FIREBASE_PROJECT_ID")),
		AllowedOrigins:  splitOrigins(os.Getenv("ALLOWED_ORIGINS")),
		LogLevel:        valueOr("LOG_LEVEL", "info"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.FirebaseProject == "" {
		return Config{}, fmt.Errorf("FIREBASE_PROJECT_ID is required")
	}
	port, portErr := strconv.Atoi(cfg.Port)
	if portErr != nil || port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("PORT must be a valid port number")
	}
	if len(cfg.AllowedOrigins) == 0 {
		return Config{}, fmt.Errorf("ALLOWED_ORIGINS must contain at least one frontend origin")
	}
	switch strings.ToLower(cfg.LogLevel) {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, fmt.Errorf("LOG_LEVEL must be debug, info, warn, or error")
	}
	return cfg, nil
}

func valueOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func splitOrigins(value string) []string {
	var origins []string
	for _, origin := range strings.Split(value, ",") {
		if clean := strings.TrimSpace(origin); clean != "" {
			origins = append(origins, clean)
		}
	}
	return origins
}
