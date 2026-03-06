package ai

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"fintrack/backend/internal/models"
)

type BudgetUsage struct {
	Category    string
	LimitAmount float64
	SpentAmount float64
}

type AdviceInput struct {
	Month             string
	ExpenseByCategory []models.CategoryTotal
	BudgetUsage       []BudgetUsage
	Income            float64
	Expense           float64
}

type ParsedTransaction struct {
	Type        string
	Category    string
	Amount      float64
	Description string
	Confidence  float64
}

type Analyzer struct {
	openai *OpenAIClient
}

func NewAnalyzer(apiKey, model string) *Analyzer {
	var client *OpenAIClient
	if strings.TrimSpace(apiKey) != "" {
		client = NewOpenAIClient(apiKey, model)
	}
	return &Analyzer{openai: client}
}

func (a *Analyzer) Categorize(text string, amount float64) models.CategorizeResponse {
	clean := strings.ToLower(strings.TrimSpace(text))
	typeVal := "expense"
	if amount < 0 {
		amount = math.Abs(amount)
	}

	incomeWords := []string{"зарп", "salary", "доход", "прем", "refund", "кэшбек", "cashback", "дивид", "gift"}
	for _, w := range incomeWords {
		if strings.Contains(clean, w) {
			typeVal = "income"
			break
		}
	}
	if strings.HasPrefix(clean, "+") {
		typeVal = "income"
	}
	if strings.HasPrefix(clean, "-") {
		typeVal = "expense"
	}

	keywordMap := map[string][]string{
		"Продукты":         {"продукт", "магаз", "пятер", "магнит", "перекрест", "еда", "food", "grocer", "supermarket"},
		"Транспорт":        {"такси", "метро", "бенз", "автобус", "transport", "bus", "uber", "яндекс"},
		"Кафе и рестораны": {"кафе", "ресторан", "кофе", "coffee", "delivery", "пицца", "burger", "еда вне дома"},
		"Развлечения":      {"кино", "игра", "netflix", "steam", "развлеч", "концерт", "подписка"},
		"Здоровье":         {"аптек", "врач", "лекар", "health", "clinic", "мед"},
		"Образование":      {"курс", "обуч", "книга", "education", "udemy", "skill"},
		"Жилье":            {"аренд", "квартплат", "жкх", "коммун", "rent", "utility"},
		"Связь":            {"интернет", "мобил", "связ", "telecom", "sim"},
		"Одежда":           {"одежд", "обув", "clothes", "shop"},
		"Прочее":           {},
	}

	bestCategory := "Прочее"
	bestScore := 0
	for category, words := range keywordMap {
		score := 0
		for _, w := range words {
			if strings.Contains(clean, w) {
				score++
			}
		}
		if score > bestScore {
			bestScore = score
			bestCategory = category
		}
	}

	confidence := 0.45
	if bestScore > 0 {
		confidence = math.Min(0.95, 0.55+float64(bestScore)*0.12)
	}
	if strings.TrimSpace(text) == "" {
		confidence = 0.2
	}

	return models.CategorizeResponse{
		Category:   bestCategory,
		Type:       typeVal,
		Confidence: confidence,
	}
}

func (a *Analyzer) ParseTransactionText(text string) (ParsedTransaction, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ParsedTransaction{}, fmt.Errorf("empty text")
	}

	re := regexp.MustCompile(`[-+]?\d+[\.,]?\d*`)
	match := re.FindString(trimmed)
	if match == "" {
		return ParsedTransaction{}, fmt.Errorf("amount not found")
	}
	amountRaw := strings.ReplaceAll(match, ",", ".")
	amount, err := strconv.ParseFloat(amountRaw, 64)
	if err != nil {
		return ParsedTransaction{}, fmt.Errorf("invalid amount")
	}
	amountAbs := math.Abs(amount)
	cat := a.Categorize(trimmed, amount)

	description := strings.TrimSpace(strings.Replace(trimmed, match, "", 1))
	if description == "" {
		description = "Запись из Telegram"
	}

	return ParsedTransaction{
		Type:        cat.Type,
		Category:    cat.Category,
		Amount:      amountAbs,
		Description: description,
		Confidence:  cat.Confidence,
	}, nil
}

func (a *Analyzer) ParseTransactionImage(ctx context.Context, imageURL string) (ParsedTransaction, error) {
	if a.openai == nil {
		return ParsedTransaction{}, fmt.Errorf("vision model is not configured")
	}
	return a.openai.ExtractTransactionFromImage(ctx, imageURL)
}

func (a *Analyzer) ParseTransactionsImage(ctx context.Context, imageURL string) ([]ParsedTransaction, error) {
	if a.openai == nil {
		return nil, fmt.Errorf("vision model is not configured")
	}
	return a.openai.ExtractTransactionsFromImage(ctx, imageURL)
}

func (a *Analyzer) GenerateAdvice(ctx context.Context, input AdviceInput) models.AIAdviceResponse {
	advice := make([]string, 0, 6)

	if input.Expense > input.Income && input.Income > 0 {
		overspend := input.Expense - input.Income
		advice = append(advice, fmt.Sprintf("Расходы превышают доходы на %.2f ₽. Снизьте необязательные траты в ближайший месяц.", overspend))
	}

	topCategories := make([]string, 0, 3)
	possibleSavings := 0.0
	if len(input.ExpenseByCategory) > 0 {
		sorted := append([]models.CategoryTotal(nil), input.ExpenseByCategory...)
		sort.Slice(sorted, func(i, j int) bool {
			return sorted[i].Total > sorted[j].Total
		})

		totalExpense := input.Expense
		if totalExpense <= 0 {
			for _, c := range sorted {
				totalExpense += c.Total
			}
		}

		for i := 0; i < len(sorted) && i < 3; i++ {
			topCategories = append(topCategories, sorted[i].Category)
		}

		if totalExpense > 0 {
			share := sorted[0].Total / totalExpense
			if share > 0.35 {
				advice = append(advice, fmt.Sprintf("Категория '%s' занимает %.0f%% всех расходов. Попробуйте снизить её минимум на 10%%.", sorted[0].Category, share*100))
				possibleSavings += sorted[0].Total * 0.1
			}
		}
	}

	for _, b := range input.BudgetUsage {
		if b.LimitAmount <= 0 {
			continue
		}
		if b.SpentAmount > b.LimitAmount {
			over := b.SpentAmount - b.LimitAmount
			advice = append(advice, fmt.Sprintf("Бюджет по категории '%s' превышен на %.2f ₽.", b.Category, over))
			possibleSavings += over * 0.4
		}
	}

	if len(advice) == 0 {
		advice = append(advice,
			"Финансовая динамика стабильная. Продолжайте вести учёт и обновляйте бюджеты ежемесячно.",
			"Рекомендуется откладывать минимум 10% от дохода в резервный фонд.",
		)
	}

	if a.openai != nil {
		prompt := a.buildPrompt(input, advice)
		if extra, err := a.openai.GenerateAdvice(ctx, prompt); err == nil && len(extra) > 0 {
			advice = extra
		}
	}

	return models.AIAdviceResponse{
		Month:           input.Month,
		Advice:          advice,
		TopCategories:   topCategories,
		PossibleSavings: math.Round(possibleSavings*100) / 100,
	}
}

func (a *Analyzer) buildPrompt(input AdviceInput, localAdvice []string) string {
	var b strings.Builder
	b.WriteString("Ты финансовый помощник. Дай до 5 конкретных советов на русском языке.\\n")
	b.WriteString(fmt.Sprintf("Месяц: %s\\n", input.Month))
	b.WriteString(fmt.Sprintf("Доход: %.2f, Расход: %.2f\\n", input.Income, input.Expense))
	b.WriteString("Топ расходов по категориям:\\n")
	for _, c := range input.ExpenseByCategory {
		b.WriteString(fmt.Sprintf("- %s: %.2f\\n", c.Category, c.Total))
	}
	b.WriteString("Бюджеты:\\n")
	for _, bu := range input.BudgetUsage {
		b.WriteString(fmt.Sprintf("- %s: лимит %.2f, потрачено %.2f\\n", bu.Category, bu.LimitAmount, bu.SpentAmount))
	}
	b.WriteString("Локальные советы:\\n")
	for _, a := range localAdvice {
		b.WriteString("- ")
		b.WriteString(a)
		b.WriteString("\\n")
	}
	b.WriteString("Верни только список советов без лишнего текста.")
	return b.String()
}
