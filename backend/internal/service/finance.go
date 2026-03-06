package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"fintrack/backend/internal/models"
	"fintrack/backend/internal/repo"

	"github.com/redis/go-redis/v9"
)

type FinanceService struct {
	repo  *repo.Repository
	redis *redis.Client
}

func NewFinanceService(r *repo.Repository, redisClient *redis.Client) *FinanceService {
	return &FinanceService{repo: r, redis: redisClient}
}

func (s *FinanceService) InvalidateUserCache(ctx context.Context, userID string) {
	if s.redis == nil {
		return
	}
	pattern := fmt.Sprintf("report:%s:*", userID)
	iter := s.redis.Scan(ctx, 0, pattern, 0).Iterator()
	for iter.Next(ctx) {
		_ = s.redis.Del(ctx, iter.Val()).Err()
	}
}

func (s *FinanceService) GetSummary(ctx context.Context, userID string, from, to time.Time) (models.ReportSummary, error) {
	cacheKey := fmt.Sprintf("report:%s:%s:%s", userID, from.Format(time.RFC3339), to.Format(time.RFC3339))
	if s.redis != nil {
		if cached, err := s.redis.Get(ctx, cacheKey).Result(); err == nil {
			var summary models.ReportSummary
			if json.Unmarshal([]byte(cached), &summary) == nil {
				return summary, nil
			}
		}
	}

	income, expense, err := s.repo.GetSummaryTotals(ctx, userID, from, to)
	if err != nil {
		return models.ReportSummary{}, err
	}
	expenseByCategory, err := s.repo.GetCategoryTotals(ctx, userID, from, to, "expense")
	if err != nil {
		return models.ReportSummary{}, err
	}
	incomeByCategory, err := s.repo.GetCategoryTotals(ctx, userID, from, to, "income")
	if err != nil {
		return models.ReportSummary{}, err
	}
	dailyExpense, err := s.repo.GetDailyExpenseTotals(ctx, userID, from, to)
	if err != nil {
		return models.ReportSummary{}, err
	}

	summary := models.ReportSummary{
		From:              from,
		To:                to,
		TotalIncome:       income,
		TotalExpense:      expense,
		Balance:           income - expense,
		ExpenseByCategory: expenseByCategory,
		IncomeByCategory:  incomeByCategory,
		DailyExpenseTrend: dailyExpense,
	}

	if s.redis != nil {
		if raw, err := json.Marshal(summary); err == nil {
			_ = s.redis.Set(ctx, cacheKey, string(raw), 5*time.Minute).Err()
		}
	}

	return summary, nil
}
