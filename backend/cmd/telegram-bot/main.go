package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"fintrack/backend/internal/ai"
	"fintrack/backend/internal/app"
	"fintrack/backend/internal/config"
	"fintrack/backend/internal/repo"
	"fintrack/backend/internal/telegram"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	if cfg.TelegramBotToken == "" {
		log.Printf("telegram-bot disabled: TELEGRAM_BOT_TOKEN is empty")
		<-ctx.Done()
		return
	}

	db, err := app.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres error: %v", err)
	}
	defer db.Close()

	repository := repo.New(db)
	analyzer := ai.NewAnalyzer(cfg.OpenAIAPIKey, cfg.OpenAIModel)
	bot := telegram.New(cfg.TelegramBotToken, cfg.TelegramPollTimeout, repository, analyzer)

	log.Printf("telegram-bot started")
	if err := bot.Start(ctx); err != nil {
		log.Fatalf("telegram-bot error: %v", err)
	}
}
