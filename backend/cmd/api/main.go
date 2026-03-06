package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"fintrack/backend/internal/ai"
	"fintrack/backend/internal/app"
	"fintrack/backend/internal/config"
	"fintrack/backend/internal/handler"
	"fintrack/backend/internal/repo"
	"fintrack/backend/internal/service"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	db, err := app.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres error: %v", err)
	}
	defer db.Close()

	if err := app.RunSQLMigration(ctx, db, "migrations/001_init.sql"); err != nil {
		log.Fatalf("migration error: %v", err)
	}

	redisClient, err := app.NewRedis(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		log.Printf("redis unavailable, continue without cache: %v", err)
	}
	if redisClient != nil {
		defer redisClient.Close()
	}

	repository := repo.New(db)
	authService := service.NewAuthService(cfg.JWTSecret, cfg.JWTTTL)
	financeService := service.NewFinanceService(repository, redisClient)
	localAnalyzer := ai.NewAnalyzer(cfg.OpenAIAPIKey, cfg.OpenAIModel)
	aiProxy := service.NewAIProxy(cfg.AIServiceURL, localAnalyzer)
	apiHandler := handler.NewAPIHandler(repository, authService, financeService, aiProxy)

	r := chi.NewRouter()
	r.Use(chiMiddleware.RequestID)
	r.Use(chiMiddleware.RealIP)
	r.Use(chiMiddleware.Recoverer)
	r.Use(chiMiddleware.Logger)
	r.Use(app.CORS)
	apiHandler.Register(r)

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("api-service started on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	log.Printf("api-service stopped")
}
