package models

import "time"

type User struct {
	ID             string    `db:"id" json:"id"`
	Email          string    `db:"email" json:"email"`
	FullName       string    `db:"full_name" json:"full_name"`
	PasswordHash   string    `db:"password_hash" json:"-"`
	TelegramChatID *int64    `db:"telegram_chat_id" json:"telegram_chat_id,omitempty"`
	CreatedAt      time.Time `db:"created_at" json:"created_at"`
}

type RegisterRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	FullName string `json:"full_name"`
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type AuthResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

type Transaction struct {
	ID              string    `db:"id" json:"id"`
	UserID          string    `db:"user_id" json:"user_id"`
	Type            string    `db:"type" json:"type"`
	Category        string    `db:"category" json:"category"`
	Amount          float64   `db:"amount" json:"amount"`
	Description     string    `db:"description" json:"description"`
	TransactionDate time.Time `db:"transaction_date" json:"transaction_date"`
	Source          string    `db:"source" json:"source"`
	CreatedAt       time.Time `db:"created_at" json:"created_at"`
}

type TransactionInput struct {
	Type            string  `json:"type"`
	Category        string  `json:"category"`
	Amount          float64 `json:"amount"`
	Description     string  `json:"description"`
	TransactionDate string  `json:"transaction_date"`
	Source          string  `json:"source"`
}

type Budget struct {
	ID          string    `db:"id" json:"id"`
	UserID      string    `db:"user_id" json:"user_id"`
	Category    string    `db:"category" json:"category"`
	Month       time.Time `db:"month" json:"month"`
	LimitAmount float64   `db:"limit_amount" json:"limit_amount"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
}

type BudgetInput struct {
	Category    string  `json:"category"`
	Month       string  `json:"month"`
	LimitAmount float64 `json:"limit_amount"`
}

type CategoryTotal struct {
	Category string  `db:"category" json:"category"`
	Total    float64 `db:"total" json:"total"`
}

type DailyTotal struct {
	Date  time.Time `db:"day" json:"date"`
	Total float64   `db:"total" json:"total"`
}

type ReportSummary struct {
	From              time.Time       `json:"from"`
	To                time.Time       `json:"to"`
	TotalIncome       float64         `json:"total_income"`
	TotalExpense      float64         `json:"total_expense"`
	Balance           float64         `json:"balance"`
	ExpenseByCategory []CategoryTotal `json:"expense_by_category"`
	IncomeByCategory  []CategoryTotal `json:"income_by_category"`
	DailyExpenseTrend []DailyTotal    `json:"daily_expense_trend"`
}

type AIAdviceResponse struct {
	Month           string   `json:"month"`
	Advice          []string `json:"advice"`
	TopCategories   []string `json:"top_categories"`
	PossibleSavings float64  `json:"possible_savings"`
}

type CategorizeRequest struct {
	Text   string  `json:"text"`
	Amount float64 `json:"amount"`
}

type CategorizeResponse struct {
	Category   string  `json:"category"`
	Type       string  `json:"type"`
	Confidence float64 `json:"confidence"`
}

type TelegramLinkResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Command   string    `json:"command"`
}
