package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port                string
	AIServicePort       string
	DatabaseURL         string
	RedisAddr           string
	RedisPassword       string
	RedisDB             int
	JWTSecret           string
	JWTTTL              time.Duration
	OpenAIAPIKey        string
	OpenAIModel         string
	AIServiceURL        string
	TelegramBotToken    string
	TelegramPollTimeout int
	AppBaseURL          string
}

func Load() (*Config, error) {
	redisDB, err := strconv.Atoi(getEnv("REDIS_DB", "0"))
	if err != nil {
		return nil, fmt.Errorf("invalid REDIS_DB: %w", err)
	}

	jwtTTLHours, err := strconv.Atoi(getEnv("JWT_TTL_HOURS", "72"))
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_TTL_HOURS: %w", err)
	}

	pollTimeout, err := strconv.Atoi(getEnv("TELEGRAM_POLL_TIMEOUT", "30"))
	if err != nil {
		return nil, fmt.Errorf("invalid TELEGRAM_POLL_TIMEOUT: %w", err)
	}

	cfg := &Config{
		Port:                getEnv("PORT", "8080"),
		AIServicePort:       getEnv("AI_SERVICE_PORT", "8081"),
		DatabaseURL:         getEnv("DATABASE_URL", "postgres://postgres:postgres@postgres:5432/fintrack?sslmode=disable"),
		RedisAddr:           getEnv("REDIS_ADDR", "redis:6379"),
		RedisPassword:       os.Getenv("REDIS_PASSWORD"),
		RedisDB:             redisDB,
		JWTSecret:           getEnv("JWT_SECRET", "change-me-in-prod"),
		JWTTTL:              time.Duration(jwtTTLHours) * time.Hour,
		OpenAIAPIKey:        os.Getenv("OPENAI_API_KEY"),
		OpenAIModel:         getEnv("OPENAI_MODEL", "gpt-4o-mini"),
		AIServiceURL:        os.Getenv("AI_SERVICE_URL"),
		TelegramBotToken:    os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramPollTimeout: pollTimeout,
		AppBaseURL:          getEnv("APP_BASE_URL", "http://localhost:5173"),
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
