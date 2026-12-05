package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Host                string
	Port                string
	DatabasePath        string
	LLMServiceURL       string
	ProductProvider     string
	SerpAPIKey          string
	ProductCountry      string
	ProductLocale       string
	StripeSecretKey     string
	StripeWebhookSecret string
	StripePricePlus     string
	StripePricePro      string
	FrontendURL         string
	MaxBodyBytes        int64
}

func Load() Config {
	loadDotEnv()
	return Config{
		Host:                env("SERVER_HOST", "127.0.0.1"),
		Port:                env("SERVER_PORT", "8080"),
		DatabasePath:        env("DATABASE_PATH", "./data/ghostwalllet.db"),
		LLMServiceURL:       strings.TrimRight(env("LLM_SERVICE_URL", "http://127.0.0.1:8000"), "/"),
		ProductProvider:     strings.ToLower(env("PRODUCT_PROVIDER", "serpapi")),
		SerpAPIKey:          os.Getenv("SERPAPI_API_KEY"),
		ProductCountry:      env("PRODUCT_COUNTRY", "it"),
		ProductLocale:       env("PRODUCT_LOCALE", "it"),
		StripeSecretKey:     os.Getenv("STRIPE_SECRET_KEY"),
		StripeWebhookSecret: os.Getenv("STRIPE_WEBHOOK_SECRET"),
		StripePricePlus:     os.Getenv("STRIPE_PRICE_PLUS"),
		StripePricePro:      os.Getenv("STRIPE_PRICE_PRO"),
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
