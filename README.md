# FinTrack KFU 2026

Микросервисный MVP веб-сервиса для управления личными финансами.

Проект покрывает требования курсовой:
- регистрация и авторизация пользователей;
- добавление/удаление доходов и расходов;
- категоризация операций;
- планирование бюджетов по категориям;
- генерация отчётов и визуализация статистики;
- AI-анализ расходов и советы;
- интеграция с Telegram-ботом (текст + фото, при включённом AI Vision).

## Стек

- Backend: `Go 1.23`, `Chi`, `PostgreSQL`, `Redis`
- Frontend: `React + Vite + TypeScript + Recharts`
- AI: локальная эвристика + опциональный OpenAI (`gpt-4o-mini`)
- Infra: `Docker`, `Docker Compose`

## Архитектура

```mermaid
flowchart LR
  UI["Frontend (React)"] --> API["api-service (Go REST)"]
  API --> PG[(PostgreSQL)]
  API --> R[(Redis cache)]
  API --> AIS["ai-service (Go)"]
  BOT["telegram-bot (Go worker)"] --> PG
  BOT --> AIS
  TG["Telegram"] --> BOT
```

### Сервисы в `docker-compose`

- `frontend` — веб-интерфейс (`http://localhost:5173`)
- `api-service` — основной REST API (`http://localhost:8080`)
- `ai-service` — выделенный AI-сервис (внутренняя сеть compose)
- `telegram-bot` — worker для polling Telegram updates
- `postgres` — основная БД
- `redis` — кеш отчётов

## Структура проекта

```text
.
├── backend
│   ├── cmd
│   │   ├── api
│   │   ├── ai-service
│   │   └── telegram-bot
│   ├── internal
│   │   ├── ai
│   │   ├── app
│   │   ├── config
│   │   ├── handler
│   │   ├── middleware
│   │   ├── models
│   │   ├── repo
│   │   ├── service
│   │   └── telegram
│   ├── migrations
│   └── Dockerfile
├── frontend
│   ├── src
│   └── Dockerfile
├── docker-compose.yml
└── README.md
```

## Быстрый запуск (рекомендуется)

### 1. Подготовить переменные

```bash
cp .env.example .env
```

Минимально проверь:
- `JWT_SECRET`
- `TELEGRAM_BOT_TOKEN` (если нужен бот)
- `OPENAI_API_KEY` (если нужен AI Vision и улучшенные советы)

### 2. Собрать и запустить

```bash
docker compose up --build
```

### 3. Открыть приложение

- Frontend: `http://localhost:5173`
- API health: `http://localhost:8080/health`

## Переменные окружения

Основные переменные (корень `.env`):

- `JWT_SECRET` — секрет JWT
- `OPENAI_API_KEY` — ключ OpenAI (опционально)
- `OPENAI_MODEL` — модель OpenAI (по умолчанию `gpt-4o-mini`)
- `TELEGRAM_BOT_TOKEN` — токен бота (опционально)
- `VITE_API_URL` — URL API для фронтенда (`http://localhost:8080`)

## Что реализовано по функционалу

### 1) Авторизация

- `POST /api/v1/auth/register`
- `POST /api/v1/auth/login`
- JWT-защита приватных маршрутов

### 2) Транзакции

- `POST /api/v1/transactions`
- `GET /api/v1/transactions`
- `PUT /api/v1/transactions/{id}`
- `DELETE /api/v1/transactions/{id}`

Поля операции:
- `type`: `income | expense`
- `category`
- `amount`
- `description`
- `transaction_date`
- `source` (`web`, `telegram`)

### 3) Бюджеты

- `POST /api/v1/budgets` (upsert по `category+month`)
- `GET /api/v1/budgets?month=YYYY-MM`
- `DELETE /api/v1/budgets/{id}`

### 4) Отчёты и визуализация

- `GET /api/v1/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD`

Возвращает:
- общий доход
- общий расход
- баланс
- расходы/доходы по категориям
- дневной тренд расходов

### 5) AI

- `POST /api/v1/ai/categorize`
- `GET /api/v1/ai/advice?month=YYYY-MM`

Режимы:
- Без OpenAI: локальный rule-based анализ + статистика из БД
- С OpenAI: усиленные рекомендации, AI Vision для фото из Telegram

### 6) Telegram бот

- Привязка через одноразовый токен:
  - в UI нажать "Создать токен привязки"
  - отправить боту команду `/start <token>`
- После привязки:
  - отправка текстом: `350 кофе`, `1200 продукты`, `+50000 зарплата`
  - отправка фото:
    - с подписью (работает всегда)
    - без подписи — работает при `OPENAI_API_KEY` (попытка распознавания по изображению)

## Примеры запросов

### Регистрация

```bash
curl -X POST http://localhost:8080/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{"email":"student@kpfu.ru","password":"123456","full_name":"Ivan Ivanov"}'
```

### Добавить расход

```bash
curl -X POST http://localhost:8080/api/v1/transactions \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer <JWT>" \
  -d '{"type":"expense","category":"Продукты","amount":750,"description":"Пятёрочка","transaction_date":"2026-03-05"}'
```

## Локальный запуск без Docker (опционально)

Требуется: `Go`, `Node.js`, `PostgreSQL`, `Redis`.

1. Backend:
```bash
cd backend
go mod tidy
go run ./cmd/ai-service
# новый терминал
AI_SERVICE_URL=http://localhost:8081 go run ./cmd/api
# новый терминал (если нужен бот)
go run ./cmd/telegram-bot
```

2. Frontend:
```bash
cd frontend
npm install
npm run dev
```

## Идеи для развития

- OCR-пайплайн для чеков (Tesseract/Cloud Vision) + валидация сумм;
- автоматические recurring-операции;
- push-уведомления о превышении бюджета;
- роли и семейные аккаунты;
- экспорт в CSV/PDF.

---

Проект ориентирован на учебный MVP, но структура заложена так, чтобы можно было масштабировать дальше как микросервисную систему.
