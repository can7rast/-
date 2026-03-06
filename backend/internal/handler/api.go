package handler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"fintrack/backend/internal/ai"
	"fintrack/backend/internal/middleware"
	"fintrack/backend/internal/models"
	"fintrack/backend/internal/repo"
	"fintrack/backend/internal/service"

	"github.com/go-chi/chi/v5"
)

type APIHandler struct {
	repo    *repo.Repository
	auth    *service.AuthService
	finance *service.FinanceService
	ai      *service.AIProxy
}

func NewAPIHandler(repository *repo.Repository, auth *service.AuthService, finance *service.FinanceService, analyzer *service.AIProxy) *APIHandler {
	return &APIHandler{
		repo:    repository,
		auth:    auth,
		finance: finance,
		ai:      analyzer,
	}
}

func (h *APIHandler) Register(r chi.Router) {
	r.Get("/health", h.health)

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/register", h.register)
		r.Post("/auth/login", h.login)

		r.Group(func(r chi.Router) {
			r.Use(middleware.JWT(h.auth))
			r.Get("/profile", h.profile)

			r.Post("/transactions", h.createTransaction)
			r.Get("/transactions", h.listTransactions)
			r.Put("/transactions/{id}", h.updateTransaction)
			r.Delete("/transactions/{id}", h.deleteTransaction)

			r.Post("/budgets", h.upsertBudget)
			r.Get("/budgets", h.listBudgets)
			r.Delete("/budgets/{id}", h.deleteBudget)

			r.Get("/reports/summary", h.summaryReport)

			r.Post("/ai/categorize", h.categorize)
			r.Get("/ai/advice", h.advice)

			r.Post("/telegram/link-token", h.telegramLinkToken)
		})
	})
}

func (h *APIHandler) health(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *APIHandler) register(w http.ResponseWriter, r *http.Request) {
	var req models.RegisterRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !strings.Contains(req.Email, "@") {
		respondError(w, http.StatusBadRequest, "некорректный email")
		return
	}
	if len(req.Password) < 6 {
		respondError(w, http.StatusBadRequest, "пароль должен быть не короче 6 символов")
		return
	}
	if strings.TrimSpace(req.FullName) == "" {
		respondError(w, http.StatusBadRequest, "укажите имя")
		return
	}

	hash, err := h.auth.HashPassword(req.Password)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "не удалось создать пользователя")
		return
	}

	user, err := h.repo.CreateUser(r.Context(), req.Email, req.FullName, hash)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			respondError(w, http.StatusConflict, "пользователь уже существует")
			return
		}
		respondError(w, http.StatusInternalServerError, "ошибка базы данных")
		return
	}

	token, err := h.auth.GenerateToken(user.ID, user.Email)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка авторизации")
		return
	}

	respondJSON(w, http.StatusCreated, models.AuthResponse{Token: token, User: user})
}

func (h *APIHandler) login(w http.ResponseWriter, r *http.Request) {
	var req models.LoginRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	user, err := h.repo.GetUserByEmail(r.Context(), req.Email)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "неверный логин или пароль")
		return
	}
	if err := h.auth.ComparePassword(user.PasswordHash, req.Password); err != nil {
		respondError(w, http.StatusUnauthorized, "неверный логин или пароль")
		return
	}

	token, err := h.auth.GenerateToken(user.ID, user.Email)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка авторизации")
		return
	}

	respondJSON(w, http.StatusOK, models.AuthResponse{Token: token, User: user})
}

func (h *APIHandler) profile(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	if userID == "" {
		respondError(w, http.StatusUnauthorized, "не авторизован")
		return
	}
	user, err := h.repo.GetUserByID(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusNotFound, "пользователь не найден")
		return
	}
	respondJSON(w, http.StatusOK, user)
}

func (h *APIHandler) createTransaction(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	var input models.TransactionInput
	if !decodeJSON(w, r, &input) {
		return
	}

	txDate := time.Now().UTC()
	if strings.TrimSpace(input.TransactionDate) != "" {
		parsed, err := parseDate(input.TransactionDate)
		if err != nil {
			respondError(w, http.StatusBadRequest, "неверный формат даты")
			return
		}
		txDate = parsed
	}
	if err := validateTransactionInput(input); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(input.Source) == "" {
		input.Source = "web"
	}

	created, err := h.repo.CreateTransaction(r.Context(), models.Transaction{
		UserID:          userID,
		Type:            input.Type,
		Category:        input.Category,
		Amount:          input.Amount,
		Description:     input.Description,
		TransactionDate: txDate,
		Source:          input.Source,
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка сохранения транзакции")
		return
	}
	h.finance.InvalidateUserCache(r.Context(), userID)
	respondJSON(w, http.StatusCreated, created)
}

func (h *APIHandler) listTransactions(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	query := r.URL.Query()

	filter := repo.TransactionFilter{
		Type:     query.Get("type"),
		Category: query.Get("category"),
		Limit:    200,
	}
	if l := strings.TrimSpace(query.Get("limit")); l != "" {
		if li, err := strconv.Atoi(l); err == nil && li > 0 && li <= 1000 {
			filter.Limit = li
		}
	}
	if fromStr := strings.TrimSpace(query.Get("from")); fromStr != "" {
		from, err := parseDate(fromStr)
		if err != nil {
			respondError(w, http.StatusBadRequest, "неверный параметр from")
			return
		}
		filter.From = &from
	}
	if toStr := strings.TrimSpace(query.Get("to")); toStr != "" {
		to, err := parseDate(toStr)
		if err != nil {
			respondError(w, http.StatusBadRequest, "неверный параметр to")
			return
		}
		if len(toStr) == len("2006-01-02") {
			to = to.Add(24*time.Hour - time.Nanosecond)
		}
		filter.To = &to
	}

	list, err := h.repo.ListTransactions(r.Context(), userID, filter)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка загрузки транзакций")
		return
	}
	if list == nil {
		list = []models.Transaction{}
	}
	respondJSON(w, http.StatusOK, list)
}

func (h *APIHandler) updateTransaction(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	txID := chi.URLParam(r, "id")

	var input models.TransactionInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := validateTransactionInput(input); err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(input.Source) == "" {
		input.Source = "web"
	}

	txDate, err := parseDate(input.TransactionDate)
	if err != nil {
		respondError(w, http.StatusBadRequest, "неверный формат даты")
		return
	}
	if txDate.IsZero() {
		txDate = time.Now().UTC()
	}

	updated, err := h.repo.UpdateTransaction(r.Context(), userID, txID, input, txDate)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			respondError(w, http.StatusNotFound, "транзакция не найдена")
			return
		}
		respondError(w, http.StatusInternalServerError, "ошибка обновления транзакции")
		return
	}
	h.finance.InvalidateUserCache(r.Context(), userID)
	respondJSON(w, http.StatusOK, updated)
}

func (h *APIHandler) deleteTransaction(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	txID := chi.URLParam(r, "id")
	if err := h.repo.DeleteTransaction(r.Context(), userID, txID); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			respondError(w, http.StatusNotFound, "транзакция не найдена")
			return
		}
		respondError(w, http.StatusInternalServerError, "ошибка удаления транзакции")
		return
	}
	h.finance.InvalidateUserCache(r.Context(), userID)
	respondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *APIHandler) upsertBudget(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	var input models.BudgetInput
	if !decodeJSON(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.Category) == "" {
		respondError(w, http.StatusBadRequest, "категория обязательна")
		return
	}
	if input.LimitAmount <= 0 {
		respondError(w, http.StatusBadRequest, "лимит должен быть больше 0")
		return
	}

	month, err := time.Parse("2006-01", strings.TrimSpace(input.Month))
	if err != nil {
		respondError(w, http.StatusBadRequest, "месяц должен быть в формате YYYY-MM")
		return
	}
	month = time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)

	budget, err := h.repo.CreateOrUpdateBudget(r.Context(), models.Budget{
		UserID:      userID,
		Category:    input.Category,
		Month:       month,
		LimitAmount: input.LimitAmount,
	})
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка сохранения бюджета")
		return
	}
	h.finance.InvalidateUserCache(r.Context(), userID)
	respondJSON(w, http.StatusOK, budget)
}

func (h *APIHandler) listBudgets(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	monthQuery := strings.TrimSpace(r.URL.Query().Get("month"))
	var monthPtr *time.Time
	if monthQuery != "" {
		parsed, err := time.Parse("2006-01", monthQuery)
		if err != nil {
			respondError(w, http.StatusBadRequest, "месяц должен быть в формате YYYY-MM")
			return
		}
		month := time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, time.UTC)
		monthPtr = &month
	}

	budgets, err := h.repo.ListBudgets(r.Context(), userID, monthPtr)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка загрузки бюджетов")
		return
	}
	if budgets == nil {
		budgets = []models.Budget{}
	}
	respondJSON(w, http.StatusOK, budgets)
}

func (h *APIHandler) deleteBudget(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	budgetID := chi.URLParam(r, "id")
	if err := h.repo.DeleteBudget(r.Context(), userID, budgetID); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			respondError(w, http.StatusNotFound, "бюджет не найден")
			return
		}
		respondError(w, http.StatusInternalServerError, "ошибка удаления бюджета")
		return
	}
	h.finance.InvalidateUserCache(r.Context(), userID)
	respondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *APIHandler) summaryReport(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	query := r.URL.Query()

	var from time.Time
	var to time.Time
	var err error

	if strings.TrimSpace(query.Get("from")) == "" || strings.TrimSpace(query.Get("to")) == "" {
		now := time.Now().UTC()
		from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		to = from.AddDate(0, 1, 0).Add(-time.Nanosecond)
	} else {
		from, err = parseDate(query.Get("from"))
		if err != nil {
			respondError(w, http.StatusBadRequest, "неверный параметр from")
			return
		}
		to, err = parseDate(query.Get("to"))
		if err != nil {
			respondError(w, http.StatusBadRequest, "неверный параметр to")
			return
		}
		if len(strings.TrimSpace(query.Get("to"))) == len("2006-01-02") {
			to = to.Add(24*time.Hour - time.Nanosecond)
		}
	}

	summary, err := h.finance.GetSummary(r.Context(), userID, from, to)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка формирования отчёта")
		return
	}
	if summary.ExpenseByCategory == nil {
		summary.ExpenseByCategory = []models.CategoryTotal{}
	}
	if summary.IncomeByCategory == nil {
		summary.IncomeByCategory = []models.CategoryTotal{}
	}
	if summary.DailyExpenseTrend == nil {
		summary.DailyExpenseTrend = []models.DailyTotal{}
	}
	respondJSON(w, http.StatusOK, summary)
}

func (h *APIHandler) categorize(w http.ResponseWriter, r *http.Request) {
	var req models.CategorizeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		respondError(w, http.StatusBadRequest, "text обязателен")
		return
	}
	response := h.ai.Categorize(r.Context(), req.Text, req.Amount)
	respondJSON(w, http.StatusOK, response)
}

func (h *APIHandler) advice(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	if month == "" {
		month = time.Now().UTC().Format("2006-01")
	}

	start, end, err := monthBounds(month)
	if err != nil {
		respondError(w, http.StatusBadRequest, "месяц должен быть в формате YYYY-MM")
		return
	}

	expenseByCategory, err := h.repo.GetMonthlyExpenseByCategory(r.Context(), userID, start, end)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка получения данных по расходам")
		return
	}

	budgetUsageRaw, err := h.repo.GetBudgetUsage(r.Context(), userID, start)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка получения данных по бюджетам")
		return
	}
	budgetUsage := make([]ai.BudgetUsage, 0, len(budgetUsageRaw))
	for _, u := range budgetUsageRaw {
		budgetUsage = append(budgetUsage, ai.BudgetUsage{
			Category:    u.Category,
			LimitAmount: u.LimitAmount,
			SpentAmount: u.SpentAmount,
		})
	}

	income, expense, err := h.repo.GetSummaryTotals(r.Context(), userID, start, end)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка получения суммарных данных")
		return
	}

	response := h.ai.GenerateAdvice(r.Context(), ai.AdviceInput{
		Month:             month,
		ExpenseByCategory: expenseByCategory,
		BudgetUsage:       budgetUsage,
		Income:            income,
		Expense:           expense,
	})
	if response.Advice == nil {
		response.Advice = []string{}
	}
	if response.TopCategories == nil {
		response.TopCategories = []string{}
	}

	respondJSON(w, http.StatusOK, response)
}

func (h *APIHandler) telegramLinkToken(w http.ResponseWriter, r *http.Request) {
	userID := middleware.UserIDFromContext(r.Context())
	token, err := randomToken(16)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "не удалось создать токен")
		return
	}
	expiresAt := time.Now().UTC().Add(24 * time.Hour)
	if err := h.repo.CreateTelegramLinkToken(r.Context(), userID, token, expiresAt); err != nil {
		respondError(w, http.StatusInternalServerError, "ошибка создания токена")
		return
	}
	respondJSON(w, http.StatusOK, models.TelegramLinkResponse{
		Token:     token,
		ExpiresAt: expiresAt,
		Command:   fmt.Sprintf("/start %s", token),
	})
}

func randomToken(bytesLen int) (string, error) {
	buf := make([]byte, bytesLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		respondError(w, http.StatusBadRequest, "некорректный JSON")
		return false
	}
	return true
}

func validateTransactionInput(input models.TransactionInput) error {
	if strings.TrimSpace(input.Type) == "" {
		return errors.New("поле type обязательно")
	}
	t := strings.ToLower(strings.TrimSpace(input.Type))
	if t != "income" && t != "expense" {
		return errors.New("type должен быть income или expense")
	}
	if strings.TrimSpace(input.Category) == "" {
		return errors.New("поле category обязательно")
	}
	if input.Amount <= 0 {
		return errors.New("amount должен быть больше 0")
	}
	return nil
}
