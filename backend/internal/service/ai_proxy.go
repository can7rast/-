package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"fintrack/backend/internal/ai"
	"fintrack/backend/internal/models"
)

type AIProxy struct {
	remoteURL string
	local     *ai.Analyzer
	http      *http.Client
}

func NewAIProxy(remoteURL string, local *ai.Analyzer) *AIProxy {
	return &AIProxy{
		remoteURL: strings.TrimRight(strings.TrimSpace(remoteURL), "/"),
		local:     local,
		http: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

func (p *AIProxy) Categorize(ctx context.Context, text string, amount float64) models.CategorizeResponse {
	if p.remoteURL == "" {
		return p.local.Categorize(text, amount)
	}

	payload := models.CategorizeRequest{Text: text, Amount: amount}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.remoteURL+"/categorize", bytes.NewReader(body))
	if err != nil {
		return p.local.Categorize(text, amount)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.http.Do(req)
	if err != nil {
		return p.local.Categorize(text, amount)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return p.local.Categorize(text, amount)
	}

	var parsed models.CategorizeResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return p.local.Categorize(text, amount)
	}
	if parsed.Category == "" {
		return p.local.Categorize(text, amount)
	}
	return parsed
}

func (p *AIProxy) ParseTransactionText(text string) (ai.ParsedTransaction, error) {
	return p.local.ParseTransactionText(text)
}

func (p *AIProxy) GenerateAdvice(ctx context.Context, input ai.AdviceInput) models.AIAdviceResponse {
	if p.remoteURL == "" {
		return p.local.GenerateAdvice(ctx, input)
	}

	body, _ := json.Marshal(input)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.remoteURL+"/advice", bytes.NewReader(body))
	if err != nil {
		return p.local.GenerateAdvice(ctx, input)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.http.Do(req)
	if err != nil {
		return p.local.GenerateAdvice(ctx, input)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		_ = raw
		return p.local.GenerateAdvice(ctx, input)
	}

	var out models.AIAdviceResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return p.local.GenerateAdvice(ctx, input)
	}
	if len(out.Advice) == 0 {
		return p.local.GenerateAdvice(ctx, input)
	}
	return out
}

func (p *AIProxy) Healthcheck(ctx context.Context) error {
	if p.remoteURL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.remoteURL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ai service returned status %d", resp.StatusCode)
	}
	return nil
}
