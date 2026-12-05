package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port                string
	DatabasePath        string
	LLMServiceURL       string
	StripeSecretKey     string
	StripeWebhookSecret string
	FrontendURL         string
	MaxBodyBytes        int64
}

func Load() Config {
	loadDotEnv()
	return Config{
		Port:                env("SERVER_PORT", "8080"),
		DatabasePath:        env("DATABASE_PATH", "./data/ghostwallet.db"),
		LLMServiceURL:       strings.TrimRight(env("LLM_SERVICE_URL", "http://localhost:8000"), "/"),
		StripeSecretKey:     os.Getenv("STRIPE_SECRET_KEY"),
		StripeWebhookSecret: os.Getenv("STRIPE_WEBHOOK_SECRET"),
		FrontendURL:         strings.TrimRight(env("FRONTEND_URL", "http://localhost:4200"), "/"),
		MaxBodyBytes:        envInt64("MAX_BODY_BYTES", 1<<20),
	}
}

func loadDotEnv() {
	file, err := os.Open(".env")
	if err != nil {
		return
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		value = strings.Trim(value, "\"'")
		if key != "" && os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	value, err := strconv.ParseInt(os.Getenv(key), 10, 64)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}
