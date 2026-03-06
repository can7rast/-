FROM golang:1.23-alpine AS builder
WORKDIR /app

RUN apk add --no-cache git

COPY go.mod go.sum* ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/api-service ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/ai-service ./cmd/ai-service
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/telegram-bot ./cmd/telegram-bot

FROM alpine:3.20
WORKDIR /app
RUN apk add --no-cache \
    ca-certificates \
    tzdata \
    tesseract-ocr \
    tesseract-ocr-data-rus \
    tesseract-ocr-data-eng

COPY --from=builder /out/api-service /usr/local/bin/api-service
COPY --from=builder /out/ai-service /usr/local/bin/ai-service
COPY --from=builder /out/telegram-bot /usr/local/bin/telegram-bot
COPY --from=builder /app/migrations /app/migrations

EXPOSE 8080 8081
