package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type OpenAIClient struct {
	apiKey string
	model  string
	http   *http.Client
}

func NewOpenAIClient(apiKey, model string) *OpenAIClient {
	return &OpenAIClient{
		apiKey: strings.TrimSpace(apiKey),
		model:  strings.TrimSpace(model),
		http: &http.Client{
			Timeout: 25 * time.Second,
		},
	}
}

func (c *OpenAIClient) GenerateAdvice(ctx context.Context, prompt string) ([]string, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("api key not configured")
	}

	body := map[string]any{
		"model": c.model,
		"input": []map[string]any{
			{
				"role": "user",
				"content": []map[string]string{
					{"type": "input_text", "text": prompt},
				},
			},
		},
	}
	b, _ := json.Marshal(body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/responses", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("openai error: %s", string(raw))
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	textParts, err := readOutputText(raw)
	if err != nil {
		return nil, err
	}
	if len(textParts) == 0 {
		return nil, fmt.Errorf("empty openai response")
	}

	lines := strings.Split(strings.Join(textParts, "\n"), "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		clean := strings.TrimSpace(strings.TrimLeft(line, "-•1234567890.) "))
		if clean != "" {
			result = append(result, clean)
		}
	}
	if len(result) == 0 {
		result = append(result, strings.TrimSpace(strings.Join(textParts, " ")))
	}
	if len(result) > 5 {
		result = result[:5]
	}
	return result, nil
}

func (c *OpenAIClient) ExtractTransactionsFromImage(ctx context.Context, imageURL string) ([]ParsedTransaction, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("api key not configured")
	}
	if strings.TrimSpace(imageURL) == "" {
		return nil, fmt.Errorf("image url is empty")
	}

	body := map[string]any{
		"model": c.model,
		"input": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "input_text",
						"text": "Проанализируй скриншот банковских операций и выдели ВСЕ отдельные операции. Верни строго JSON-массив без markdown. Формат элемента: {\"amount\": number, \"type\": \"expense|income\", \"category\": \"строка\", \"description\": \"строка\", \"confidence\": number}.",
					},
					{
						"type":      "input_image",
						"image_url": imageURL,
					},
				},
			},
		},
	}
	b, _ := json.Marshal(body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/responses", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("openai error: %s", string(raw))
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	textParts, err := readOutputText(raw)
	if err != nil {
		return nil, err
	}
	if len(textParts) == 0 {
		return nil, fmt.Errorf("empty openai response")
	}

	joined := strings.Join(textParts, "\n")
	arrayStart := strings.Index(joined, "[")
	arrayEnd := strings.LastIndex(joined, "]")
	if arrayStart == -1 || arrayEnd == -1 || arrayStart >= arrayEnd {
		return nil, fmt.Errorf("json array payload not found in model output")
	}

	var parsed []map[string]any
	if err := json.Unmarshal([]byte(joined[arrayStart:arrayEnd+1]), &parsed); err != nil {
		return nil, err
	}
	if len(parsed) == 0 {
		return nil, fmt.Errorf("model returned empty transactions array")
	}

	result := make([]ParsedTransaction, 0, len(parsed))
	for _, item := range parsed {
		amount, err := parseAmountAny(item["amount"])
		if err != nil {
			continue
		}
		tx, ok := sanitizeParsedTransaction(
			amount,
			asString(item["type"]),
			asString(item["category"]),
			asString(item["description"]),
			parseConfidenceAny(item["confidence"]),
		)
		if !ok {
			continue
		}
		result = append(result, tx)
	}

	if len(result) == 0 {
		return nil, fmt.Errorf("could not parse transactions from model output")
	}
	if len(result) > 25 {
		result = result[:25]
	}
	return result, nil
}

func (c *OpenAIClient) ExtractTransactionFromImage(ctx context.Context, imageURL string) (ParsedTransaction, error) {
	if txs, err := c.ExtractTransactionsFromImage(ctx, imageURL); err == nil && len(txs) > 0 {
		return txs[0], nil
	}

	if c.apiKey == "" {
		return ParsedTransaction{}, fmt.Errorf("api key not configured")
	}
	if strings.TrimSpace(imageURL) == "" {
		return ParsedTransaction{}, fmt.Errorf("image url is empty")
	}

	body := map[string]any{
		"model": c.model,
		"input": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "input_text",
						"text": "Проанализируй фото чека/скрина и верни строго JSON без markdown: {\"amount\": number, \"type\": \"expense|income\", \"category\": \"строка\", \"description\": \"строка\", \"confidence\": number}. Если данных мало, сделай best effort.",
					},
					{
						"type":      "input_image",
						"image_url": imageURL,
					},
				},
			},
		},
	}
	b, _ := json.Marshal(body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.openai.com/v1/responses", bytes.NewReader(b))
	if err != nil {
		return ParsedTransaction{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return ParsedTransaction{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return ParsedTransaction{}, fmt.Errorf("openai error: %s", string(raw))
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return ParsedTransaction{}, err
	}
	textParts, err := readOutputText(raw)
	if err != nil {
		return ParsedTransaction{}, err
	}
	if len(textParts) == 0 {
		return ParsedTransaction{}, fmt.Errorf("empty openai response")
	}

	joined := strings.Join(textParts, "\n")
	objStart := strings.Index(joined, "{")
	objEnd := strings.LastIndex(joined, "}")
	if objStart == -1 || objEnd == -1 || objStart >= objEnd {
		return ParsedTransaction{}, fmt.Errorf("json payload not found in model output")
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(joined[objStart:objEnd+1]), &parsed); err != nil {
		re := regexp.MustCompile(`[-+]?\d+[\.,]?\d*`)
		match := re.FindString(joined)
		if match == "" {
			return ParsedTransaction{}, err
		}
		amount, convErr := strconv.ParseFloat(strings.ReplaceAll(match, ",", "."), 64)
		if convErr != nil {
			return ParsedTransaction{}, err
		}
		tx, ok := sanitizeParsedTransaction(amount, "expense", "Прочее", "Запись по фото из Telegram", 0.45)
		if !ok {
			return ParsedTransaction{}, fmt.Errorf("could not parse amount from image")
		}
		return tx, nil
	}

	amount, err := parseAmountAny(parsed["amount"])
	if err != nil {
		return ParsedTransaction{}, err
	}
	tx, ok := sanitizeParsedTransaction(
		amount,
		asString(parsed["type"]),
		asString(parsed["category"]),
		asString(parsed["description"]),
		parseConfidenceAny(parsed["confidence"]),
	)
	if !ok {
		return ParsedTransaction{}, fmt.Errorf("could not parse amount from image")
	}

	return tx, nil
}

func sanitizeParsedTransaction(amount float64, txType, category, description string, confidence float64) (ParsedTransaction, bool) {
	if amount < 0 {
		amount = -amount
	}
	if amount == 0 {
		return ParsedTransaction{}, false
	}

	typeValue := strings.ToLower(strings.TrimSpace(txType))
	if typeValue != "income" {
		typeValue = "expense"
	}

	category = strings.TrimSpace(category)
	if category == "" {
		category = "Прочее"
	}

	description = strings.TrimSpace(description)
	if description == "" {
		description = "Запись из Telegram (AI)"
	}

	if confidence <= 0 || confidence > 1 {
		confidence = 0.62
	}

	return ParsedTransaction{
		Type:        typeValue,
		Category:    category,
		Amount:      amount,
		Description: description,
		Confidence:  confidence,
	}, true
}

func parseAmountAny(v any) (float64, error) {
	switch value := v.(type) {
	case float64:
		return value, nil
	case json.Number:
		return value.Float64()
	case string:
		clean := strings.TrimSpace(value)
		clean = strings.ReplaceAll(clean, " ", "")
		clean = strings.ReplaceAll(clean, "\u00a0", "")
		clean = strings.ReplaceAll(clean, "₽", "")
		clean = strings.ReplaceAll(clean, "руб.", "")
		clean = strings.ReplaceAll(clean, ",", ".")
		re := regexp.MustCompile(`[-+]?\d+[\.]?\d*`)
		match := re.FindString(clean)
		if match == "" {
			return 0, fmt.Errorf("invalid amount string")
		}
		parsed, err := strconv.ParseFloat(match, 64)
		if err != nil {
			return 0, err
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("unsupported amount type")
	}
}

func parseConfidenceAny(v any) float64 {
	switch value := v.(type) {
	case float64:
		return value
	case json.Number:
		parsed, _ := value.Float64()
		return parsed
	case string:
		parsed, _ := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(value), ",", "."), 64)
		return parsed
	default:
		return 0
	}
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func readOutputText(raw []byte) ([]string, error) {
	var parsed struct {
		Output []struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}

	textParts := make([]string, 0, 8)
	for _, o := range parsed.Output {
		for _, c := range o.Content {
			if c.Type == "output_text" && strings.TrimSpace(c.Text) != "" {
				textParts = append(textParts, c.Text)
			}
		}
	}
	return textParts, nil
}
