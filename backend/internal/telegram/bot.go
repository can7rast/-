package telegram

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"fintrack/backend/internal/ai"
	"fintrack/backend/internal/models"
	"fintrack/backend/internal/repo"
)

type Bot struct {
	token       string
	baseURL     string
	pollTimeout int
	repo        *repo.Repository
	analyzer    *ai.Analyzer
	http        *http.Client
}

func New(token string, pollTimeout int, repository *repo.Repository, analyzer *ai.Analyzer) *Bot {
	return &Bot{
		token:       strings.TrimSpace(token),
		baseURL:     fmt.Sprintf("https://api.telegram.org/bot%s", strings.TrimSpace(token)),
		pollTimeout: pollTimeout,
		repo:        repository,
		analyzer:    analyzer,
		http: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

func (b *Bot) Start(ctx context.Context) error {
	if b.token == "" {
		return nil
	}
	offset := 0

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		updates, err := b.getUpdates(ctx, offset)
		if err != nil {
			time.Sleep(2 * time.Second)
			continue
		}
		for _, upd := range updates {
			offset = upd.UpdateID + 1
			if upd.Message != nil {
				b.handleMessage(ctx, upd.Message)
			}
		}
	}
}

func (b *Bot) handleMessage(ctx context.Context, msg *telegramMessage) {
	text := strings.TrimSpace(msg.Text)
	caption := strings.TrimSpace(msg.Caption)

	if strings.HasPrefix(text, "/start") {
		b.handleStartCommand(ctx, msg.Chat.ID, text)
		return
	}

	user, err := b.repo.GetUserByTelegramChat(ctx, msg.Chat.ID)
	if err != nil {
		_ = b.sendMessage(ctx, msg.Chat.ID, "Сначала привяжите Telegram к аккаунту. В веб-приложении получите команду /start <token> и отправьте её сюда.")
		return
	}

	content := text
	if content == "" {
		content = caption
	}

	parsedList := make([]ai.ParsedTransaction, 0, 8)
	if content != "" {
		parsedText, err := b.analyzer.ParseTransactionText(content)
		if err != nil {
			_ = b.sendMessage(ctx, msg.Chat.ID, "Не смог распознать сумму. Пример: 420 транспорт или +50000 зарплата")
			return
		}
		parsedList = append(parsedList, parsedText)
	} else if len(msg.Photo) > 0 {
		lastPhoto := msg.Photo[len(msg.Photo)-1]
		parsedPhoto, err := b.parseFromPhoto(ctx, lastPhoto.FileID)
		if err != nil {
			_ = b.sendMessage(ctx, msg.Chat.ID, "Фото получено, но операции не удалось извлечь. Добавьте подпись с суммой или проверьте качество скриншота.")
			return
		}
		parsedList = append(parsedList, parsedPhoto...)
	} else {
		_ = b.sendMessage(ctx, msg.Chat.ID, "Отправьте сообщение в формате: 350 кофе или +70000 зарплата. Для фото добавьте подпись с суммой.")
		return
	}

	if len(parsedList) == 0 {
		_ = b.sendMessage(ctx, msg.Chat.ID, "Не удалось сохранить операцию. Попробуйте ещё раз.")
		return
	}

	created := make([]models.Transaction, 0, len(parsedList))
	for _, parsed := range parsedList {
		item, err := b.repo.CreateTransaction(ctx, models.Transaction{
			UserID:          user.ID,
			Type:            parsed.Type,
			Category:        parsed.Category,
			Amount:          parsed.Amount,
			Description:     parsed.Description,
			TransactionDate: time.Now().UTC(),
			Source:          "telegram",
		})
		if err == nil {
			created = append(created, item)
		}
	}

	if len(created) == 0 {
		_ = b.sendMessage(ctx, msg.Chat.ID, "Не удалось сохранить операции. Попробуйте ещё раз.")
		return
	}

	if len(created) == 1 {
		reply := fmt.Sprintf("Сохранено: %s %.2f ₽, категория: %s.", mapType(created[0].Type), created[0].Amount, created[0].Category)
		_ = b.sendMessage(ctx, msg.Chat.ID, reply)
		return
	}

	var reply strings.Builder
	reply.WriteString(fmt.Sprintf("Сохранено %d операций:\\n", len(created)))
	previewLimit := len(created)
	if previewLimit > 5 {
		previewLimit = 5
	}
	for i := 0; i < previewLimit; i++ {
		tx := created[i]
		reply.WriteString(fmt.Sprintf("%d) %s %.2f ₽ — %s\\n", i+1, mapType(tx.Type), tx.Amount, tx.Category))
	}
	if len(created) > previewLimit {
		reply.WriteString(fmt.Sprintf("... и ещё %d операций.", len(created)-previewLimit))
	}

	reply.WriteString("\\nПроверьте категории в веб-интерфейсе, при необходимости скорректируйте.")
	_ = b.sendMessage(ctx, msg.Chat.ID, reply.String())
}

func mapType(txType string) string {
	if txType == "income" {
		return "доход"
	}
	return "расход"
}

func (b *Bot) handleStartCommand(ctx context.Context, chatID int64, text string) {
	parts := strings.Fields(text)
	if len(parts) < 2 {
		_ = b.sendMessage(ctx, chatID, "Нужен токен привязки. Получите его в веб-приложении в разделе Telegram.")
		return
	}

	userID, err := b.repo.ConsumeTelegramLinkToken(ctx, parts[1])
	if err != nil {
		_ = b.sendMessage(ctx, chatID, "Токен недействителен или истёк. Сгенерируйте новый в веб-приложении.")
		return
	}

	if err := b.repo.BindTelegramChat(ctx, userID, chatID); err != nil {
		_ = b.sendMessage(ctx, chatID, "Не удалось привязать чат. Попробуйте ещё раз.")
		return
	}

	_ = b.sendMessage(ctx, chatID, "Telegram успешно привязан. Теперь можно отправлять расходы текстом или фото с подписью.")
}

func (b *Bot) getUpdates(ctx context.Context, offset int) ([]telegramUpdate, error) {
	payload := map[string]any{
		"offset":          offset,
		"timeout":         b.pollTimeout,
		"allowed_updates": []string{"message"},
	}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"/getUpdates", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := b.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("telegram updates error: %s", string(raw))
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		OK     bool             `json:"ok"`
		Result []telegramUpdate `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if !parsed.OK {
		return nil, fmt.Errorf("telegram returned !ok")
	}
	return parsed.Result, nil
}

func (b *Bot) parseFromPhoto(ctx context.Context, fileID string) ([]ai.ParsedTransaction, error) {
	filePath, err := b.getFilePath(ctx, fileID)
	if err != nil {
		return nil, err
	}

	imageInput, prepErr := b.buildImageInput(ctx, filePath)
	if prepErr != nil {
		log.Printf("telegram image prep fallback to URL: %v", prepErr)
		imageInput = fmt.Sprintf("https://api.telegram.org/file/bot%s/%s", b.token, filePath)
	}

	list, listErr := b.analyzer.ParseTransactionsImage(ctx, imageInput)
	if listErr == nil && len(list) > 0 {
		return list, nil
	}
	if listErr != nil {
		log.Printf("ai parse transactions failed: %v", listErr)
	}

	if listErr != nil && isQuotaError(listErr) {
		ocrList, ocrErr := b.parseFromPhotoOCR(ctx, filePath)
		if ocrErr == nil && len(ocrList) > 0 {
			log.Printf("ocr fallback (quota) extracted %d transaction(s)", len(ocrList))
			return ocrList, nil
		}
		if ocrErr != nil {
			log.Printf("ocr fallback (quota) failed: %v", ocrErr)
			return nil, ocrErr
		}
	}

	single, singleErr := b.analyzer.ParseTransactionImage(ctx, imageInput)
	if singleErr != nil {
		log.Printf("ai parse single transaction failed: %v", singleErr)
		ocrList, ocrErr := b.parseFromPhotoOCR(ctx, filePath)
		if ocrErr == nil && len(ocrList) > 0 {
			log.Printf("ocr fallback extracted %d transaction(s)", len(ocrList))
			return ocrList, nil
		}
		if ocrErr != nil {
			log.Printf("ocr fallback failed: %v", ocrErr)
		}

		if listErr != nil && ocrErr != nil {
			return nil, fmt.Errorf("ai and ocr failed: ai_list=%v; ai_single=%v; ocr=%v", listErr, singleErr, ocrErr)
		}
		if listErr != nil {
			return nil, listErr
		}
		if ocrErr != nil {
			return nil, ocrErr
		}
		return nil, singleErr
	}
	return []ai.ParsedTransaction{single}, nil
}

func (b *Bot) buildImageInput(ctx context.Context, filePath string) (string, error) {
	raw, err := b.downloadFile(ctx, filePath)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("empty telegram file")
	}
	mime := detectImageMime(filePath)
	encoded := base64.StdEncoding.EncodeToString(raw)
	return fmt.Sprintf("data:%s;base64,%s", mime, encoded), nil
}

func (b *Bot) downloadFile(ctx context.Context, filePath string) ([]byte, error) {
	url := fmt.Sprintf("https://api.telegram.org/file/bot%s/%s", b.token, filePath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("telegram file download error: %s", string(raw))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 25*1024*1024))
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func detectImageMime(filePath string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "image/jpeg"
	}
}

func isQuotaError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "insufficient_quota")
}

func (b *Bot) getFilePath(ctx context.Context, fileID string) (string, error) {
	payload := map[string]any{
		"file_id": fileID,
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"/getFile", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := b.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return "", fmt.Errorf("telegram getFile error: %s", string(raw))
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var parsed struct {
		OK     bool `json:"ok"`
		Result struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	if !parsed.OK || parsed.Result.FilePath == "" {
		return "", fmt.Errorf("telegram getFile returned empty file path")
	}
	return parsed.Result.FilePath, nil
}

func (b *Bot) sendMessage(ctx context.Context, chatID int64, text string) error {
	payload := map[string]any{
		"chat_id": chatID,
		"text":    text,
	}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := b.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("telegram send message error: %s", string(raw))
	}
	return nil
}

type telegramUpdate struct {
	UpdateID int              `json:"update_id"`
	Message  *telegramMessage `json:"message"`
}

type telegramMessage struct {
	Chat    telegramChat    `json:"chat"`
	Text    string          `json:"text"`
	Caption string          `json:"caption"`
	Photo   []telegramPhoto `json:"photo"`
}

type telegramChat struct {
	ID int64 `json:"id"`
}

type telegramPhoto struct {
	FileID string `json:"file_id"`
}
