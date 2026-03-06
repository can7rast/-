package telegram

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"fintrack/backend/internal/ai"
)

var (
	amountLineRegex = regexp.MustCompile(`([+\-−–]?)\s*([0-9]{1,3}(?:[ \x{A0}\x{202F}][0-9]{3})*(?:[\.,][0-9]{1,2})?|[0-9]+(?:[\.,][0-9]{1,2})?)\s*(?:₽|[РPрp]|руб\.?|р\.?)?`)
	whitespaceRegex = regexp.MustCompile(`\s+`)
)

func (b *Bot) parseFromPhotoOCR(ctx context.Context, filePath string) ([]ai.ParsedTransaction, error) {
	text, err := b.extractTextWithTesseract(ctx, filePath)
	if err != nil {
		return nil, err
	}
	transactions := b.parseOCRTransactions(text)
	if len(transactions) == 0 {
		return nil, fmt.Errorf("ocr parsed 0 transactions")
	}
	if len(transactions) > 30 {
		transactions = transactions[:30]
	}
	return transactions, nil
}

func (b *Bot) extractTextWithTesseract(ctx context.Context, filePath string) (string, error) {
	raw, err := b.downloadFile(ctx, filePath)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("empty image file")
	}

	tmp, err := os.CreateTemp("", "tg-photo-*"+filepath.Ext(filePath))
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	cmd := exec.CommandContext(ctx, "tesseract", tmpPath, "stdout", "-l", "rus+eng", "--psm", "6")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("tesseract failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return "", fmt.Errorf("tesseract returned empty text")
	}
	return text, nil
}

func (b *Bot) parseOCRTransactions(rawText string) []ai.ParsedTransaction {
	lines := normalizeOCRLines(rawText)
	result := make([]ai.ParsedTransaction, 0, 10)
	seen := make(map[string]struct{})

	for idx, line := range lines {
		matches := amountLineRegex.FindAllStringSubmatch(line, -1)
		if len(matches) == 0 {
			continue
		}

		match := pickMainAmountMatch(matches)
		if len(match) < 3 {
			continue
		}

		amount, err := parseOCRAmount(match[2])
		if err != nil || amount <= 0 {
			continue
		}
		if amount < 20 {
			continue
		}

		description := strings.TrimSpace(amountLineRegex.ReplaceAllString(line, ""))
		description = sanitizeOCRText(description)
		if description == "" || isWeakLabel(description) {
			description = findFallbackDescription(lines, idx)
		}
		if description == "" || isSystemLabel(description) {
			continue
		}

		txType := "expense"
		sign := strings.TrimSpace(match[1])
		switch sign {
		case "+":
			txType = "income"
		case "-", "−", "–":
			txType = "expense"
		default:
			predicted := b.analyzer.Categorize(description, amount)
			txType = predicted.Type
		}

		predicted := b.analyzer.Categorize(description, amount)
		entry := ai.ParsedTransaction{
			Type:        txType,
			Category:    predicted.Category,
			Amount:      amount,
			Description: description,
			Confidence:  0.5,
		}

		key := fmt.Sprintf("%s|%.2f|%s", strings.ToLower(entry.Description), entry.Amount, entry.Type)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, entry)
	}

	return result
}

func normalizeOCRLines(rawText string) []string {
	lines := strings.Split(rawText, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		clean := sanitizeOCRText(line)
		if clean != "" {
			out = append(out, clean)
		}
	}
	return out
}

func sanitizeOCRText(value string) string {
	clean := strings.ReplaceAll(value, "\u00A0", " ")
	clean = whitespaceRegex.ReplaceAllString(clean, " ")
	return strings.TrimSpace(clean)
}

func parseOCRAmount(value string) (float64, error) {
	clean := sanitizeOCRText(value)
	clean = strings.ReplaceAll(clean, " ", "")
	clean = strings.ReplaceAll(clean, "\u00A0", "")
	clean = strings.ReplaceAll(clean, "\u202F", "")
	clean = strings.ReplaceAll(clean, ",", ".")
	return strconv.ParseFloat(clean, 64)
}

func pickMainAmountMatch(matches [][]string) []string {
	var best []string
	bestValue := 0.0
	for _, m := range matches {
		if len(m) < 3 {
			continue
		}
		value, err := parseOCRAmount(m[2])
		if err != nil {
			continue
		}
		if value > bestValue {
			bestValue = value
			best = m
		}
	}
	return best
}

func findFallbackDescription(lines []string, idx int) string {
	parts := make([]string, 0, 2)
	for i := idx - 1; i >= 0 && idx-i <= 2; i-- {
		candidate := sanitizeOCRText(lines[i])
		if candidate == "" || amountLineRegex.MatchString(candidate) || isSystemLabel(candidate) || !containsLetters(candidate) {
			continue
		}
		parts = append([]string{candidate}, parts...)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " ")
}

func containsLetters(value string) bool {
	for _, r := range value {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func isWeakLabel(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	if len(v) <= 2 {
		return true
	}
	weak := map[string]struct{}{
		"сегодня":       {},
		"вчера":         {},
		"март":          {},
		"операции":      {},
		"траты":         {},
		"доходы":        {},
		"кошелёк":       {},
		"кошелек":       {},
		"без переводов": {},
	}
	_, ok := weak[v]
	return ok
}

func isSystemLabel(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" {
		return true
	}
	blocked := []string{
		"операции",
		"траты",
		"доходы",
		"сегодня",
		"вчера",
		"март",
		"без переводов",
		"закрыть",
	}
	for _, item := range blocked {
		if v == item {
			return true
		}
	}
	return false
}
