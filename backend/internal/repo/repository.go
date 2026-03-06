package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"fintrack/backend/internal/models"

	"github.com/jmoiron/sqlx"
)

var ErrNotFound = errors.New("not found")

type Repository struct {
	db *sqlx.DB
}

type TransactionFilter struct {
	From     *time.Time
	To       *time.Time
	Type     string
	Category string
	Limit    int
}

type BudgetUsage struct {
	Category    string  `db:"category" json:"category"`
	LimitAmount float64 `db:"limit_amount" json:"limit_amount"`
	SpentAmount float64 `db:"spent_amount" json:"spent_amount"`
}

func New(db *sqlx.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) CreateUser(ctx context.Context, email, fullName, passwordHash string) (models.User, error) {
	user := models.User{}
	query := `
		INSERT INTO users (email, full_name, password_hash)
		VALUES ($1, $2, $3)
		RETURNING id, email, full_name, password_hash, telegram_chat_id, created_at
	`
	err := r.db.GetContext(ctx, &user, query, strings.ToLower(strings.TrimSpace(email)), strings.TrimSpace(fullName), passwordHash)
	if err != nil {
		return models.User{}, err
	}
	return user, nil
}

func (r *Repository) GetUserByEmail(ctx context.Context, email string) (models.User, error) {
	user := models.User{}
	query := `
		SELECT id, email, full_name, password_hash, telegram_chat_id, created_at
		FROM users
		WHERE email = $1
	`
	err := r.db.GetContext(ctx, &user, query, strings.ToLower(strings.TrimSpace(email)))
	if errors.Is(err, sql.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	if err != nil {
		return models.User{}, err
	}
	return user, nil
}

func (r *Repository) GetUserByID(ctx context.Context, userID string) (models.User, error) {
	user := models.User{}
	query := `
		SELECT id, email, full_name, password_hash, telegram_chat_id, created_at
		FROM users
		WHERE id = $1
	`
	err := r.db.GetContext(ctx, &user, query, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	if err != nil {
		return models.User{}, err
	}
	return user, nil
}

func (r *Repository) GetUserByTelegramChat(ctx context.Context, chatID int64) (models.User, error) {
	user := models.User{}
	query := `
		SELECT id, email, full_name, password_hash, telegram_chat_id, created_at
		FROM users
		WHERE telegram_chat_id = $1
	`
	err := r.db.GetContext(ctx, &user, query, chatID)
	if errors.Is(err, sql.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	if err != nil {
		return models.User{}, err
	}
	return user, nil
}

func (r *Repository) BindTelegramChat(ctx context.Context, userID string, chatID int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET telegram_chat_id = $1 WHERE id = $2`, chatID, userID)
	return err
}

func (r *Repository) CreateTelegramLinkToken(ctx context.Context, userID, token string, expiresAt time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO telegram_link_tokens (token, user_id, expires_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (token) DO UPDATE SET user_id = EXCLUDED.user_id, expires_at = EXCLUDED.expires_at
	`, token, userID, expiresAt)
	return err
}

func (r *Repository) ConsumeTelegramLinkToken(ctx context.Context, token string) (string, error) {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var userID string
	err = tx.GetContext(ctx, &userID, `
		SELECT user_id
		FROM telegram_link_tokens
		WHERE token = $1 AND expires_at > NOW()
	`, token)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM telegram_link_tokens WHERE token = $1`, token); err != nil {
		return "", err
	}

	if err = tx.Commit(); err != nil {
		return "", err
	}

	return userID, nil
}

func (r *Repository) CreateTransaction(ctx context.Context, t models.Transaction) (models.Transaction, error) {
	created := models.Transaction{}
	query := `
		INSERT INTO transactions (
			user_id, type, category, amount, description, transaction_date, source
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, user_id, type, category, amount, description, transaction_date, source, created_at
	`
	err := r.db.GetContext(ctx, &created, query,
		t.UserID,
		strings.ToLower(strings.TrimSpace(t.Type)),
		strings.TrimSpace(t.Category),
		t.Amount,
		strings.TrimSpace(t.Description),
		t.TransactionDate,
		strings.TrimSpace(t.Source),
	)
	if err != nil {
		return models.Transaction{}, err
	}
	return created, nil
}

func (r *Repository) ListTransactions(ctx context.Context, userID string, filter TransactionFilter) ([]models.Transaction, error) {
	query := `
		SELECT id, user_id, type, category, amount, description, transaction_date, source, created_at
		FROM transactions
		WHERE user_id = $1
	`
	args := []any{userID}
	idx := 2

	if filter.From != nil {
		query += fmt.Sprintf(" AND transaction_date >= $%d", idx)
		args = append(args, *filter.From)
		idx++
	}
	if filter.To != nil {
		query += fmt.Sprintf(" AND transaction_date <= $%d", idx)
		args = append(args, *filter.To)
		idx++
	}
	if filter.Type != "" {
		query += fmt.Sprintf(" AND type = $%d", idx)
		args = append(args, strings.ToLower(strings.TrimSpace(filter.Type)))
		idx++
	}
	if filter.Category != "" {
		query += fmt.Sprintf(" AND category = $%d", idx)
		args = append(args, strings.TrimSpace(filter.Category))
		idx++
	}

	query += " ORDER BY transaction_date DESC, created_at DESC"
	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT $%d", idx)
		args = append(args, filter.Limit)
	}

	var list []models.Transaction
	if err := r.db.SelectContext(ctx, &list, query, args...); err != nil {
		return nil, err
	}
	return list, nil
}

func (r *Repository) UpdateTransaction(ctx context.Context, userID, txID string, input models.TransactionInput, txDate time.Time) (models.Transaction, error) {
	updated := models.Transaction{}
	query := `
		UPDATE transactions
		SET type = $1,
			category = $2,
			amount = $3,
			description = $4,
			transaction_date = $5,
			source = $6
		WHERE id = $7 AND user_id = $8
		RETURNING id, user_id, type, category, amount, description, transaction_date, source, created_at
	`
	err := r.db.GetContext(ctx, &updated, query,
		strings.ToLower(strings.TrimSpace(input.Type)),
		strings.TrimSpace(input.Category),
		input.Amount,
		strings.TrimSpace(input.Description),
		txDate,
		strings.TrimSpace(input.Source),
		txID,
		userID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Transaction{}, ErrNotFound
	}
	if err != nil {
		return models.Transaction{}, err
	}
	return updated, nil
}

func (r *Repository) DeleteTransaction(ctx context.Context, userID, txID string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM transactions WHERE id = $1 AND user_id = $2`, txID, userID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) CreateOrUpdateBudget(ctx context.Context, b models.Budget) (models.Budget, error) {
	stored := models.Budget{}
	query := `
		INSERT INTO budgets (user_id, category, month, limit_amount)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, category, month)
		DO UPDATE SET limit_amount = EXCLUDED.limit_amount
		RETURNING id, user_id, category, month, limit_amount, created_at
	`
	err := r.db.GetContext(ctx, &stored, query,
		b.UserID,
		strings.TrimSpace(b.Category),
		b.Month,
		b.LimitAmount,
	)
	if err != nil {
		return models.Budget{}, err
	}
	return stored, nil
}

func (r *Repository) ListBudgets(ctx context.Context, userID string, month *time.Time) ([]models.Budget, error) {
	query := `
		SELECT id, user_id, category, month, limit_amount, created_at
		FROM budgets
		WHERE user_id = $1
	`
	args := []any{userID}
	if month != nil {
		query += " AND month = $2"
		args = append(args, *month)
	}
	query += " ORDER BY month DESC, category ASC"

	var budgets []models.Budget
	if err := r.db.SelectContext(ctx, &budgets, query, args...); err != nil {
		return nil, err
	}
	return budgets, nil
}

func (r *Repository) DeleteBudget(ctx context.Context, userID, budgetID string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM budgets WHERE id = $1 AND user_id = $2`, budgetID, userID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) GetSummaryTotals(ctx context.Context, userID string, from, to time.Time) (float64, float64, error) {
	var income float64
	var expense float64

	if err := r.db.GetContext(ctx, &income, `
		SELECT COALESCE(SUM(amount), 0)
		FROM transactions
		WHERE user_id = $1 AND type = 'income' AND transaction_date BETWEEN $2 AND $3
	`, userID, from, to); err != nil {
		return 0, 0, err
	}

	if err := r.db.GetContext(ctx, &expense, `
		SELECT COALESCE(SUM(amount), 0)
		FROM transactions
		WHERE user_id = $1 AND type = 'expense' AND transaction_date BETWEEN $2 AND $3
	`, userID, from, to); err != nil {
		return 0, 0, err
	}

	return income, expense, nil
}

func (r *Repository) GetCategoryTotals(ctx context.Context, userID string, from, to time.Time, txType string) ([]models.CategoryTotal, error) {
	var totals []models.CategoryTotal
	query := `
		SELECT category, COALESCE(SUM(amount), 0) AS total
		FROM transactions
		WHERE user_id = $1 AND type = $2 AND transaction_date BETWEEN $3 AND $4
		GROUP BY category
		ORDER BY total DESC
	`
	if err := r.db.SelectContext(ctx, &totals, query, userID, txType, from, to); err != nil {
		return nil, err
	}
	return totals, nil
}

func (r *Repository) GetDailyExpenseTotals(ctx context.Context, userID string, from, to time.Time) ([]models.DailyTotal, error) {
	var totals []models.DailyTotal
	query := `
		SELECT DATE_TRUNC('day', transaction_date)::timestamptz AS day, COALESCE(SUM(amount), 0) AS total
		FROM transactions
		WHERE user_id = $1 AND type = 'expense' AND transaction_date BETWEEN $2 AND $3
		GROUP BY day
		ORDER BY day ASC
	`
	if err := r.db.SelectContext(ctx, &totals, query, userID, from, to); err != nil {
		return nil, err
	}
	return totals, nil
}

func (r *Repository) GetMonthlyExpenseByCategory(ctx context.Context, userID string, monthStart, monthEnd time.Time) ([]models.CategoryTotal, error) {
	var totals []models.CategoryTotal
	query := `
		SELECT category, COALESCE(SUM(amount), 0) AS total
		FROM transactions
		WHERE user_id = $1 AND type = 'expense' AND transaction_date BETWEEN $2 AND $3
		GROUP BY category
		ORDER BY total DESC
	`
	if err := r.db.SelectContext(ctx, &totals, query, userID, monthStart, monthEnd); err != nil {
		return nil, err
	}
	return totals, nil
}

func (r *Repository) GetBudgetUsage(ctx context.Context, userID string, monthStart time.Time) ([]BudgetUsage, error) {
	var usage []BudgetUsage
	query := `
		SELECT
			b.category,
			b.limit_amount,
			COALESCE(SUM(t.amount), 0) AS spent_amount
		FROM budgets b
		LEFT JOIN transactions t
			ON b.user_id = t.user_id
			AND b.category = t.category
			AND t.type = 'expense'
			AND DATE_TRUNC('month', t.transaction_date) = b.month
		WHERE b.user_id = $1 AND b.month = $2
		GROUP BY b.category, b.limit_amount
		ORDER BY spent_amount DESC
	`
	if err := r.db.SelectContext(ctx, &usage, query, userID, monthStart); err != nil {
		return nil, err
	}
	return usage, nil
}
