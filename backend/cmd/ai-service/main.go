package main

import (
	"encoding/json"
	"log"
	"net/http"

	"fintrack/backend/internal/ai"
	"fintrack/backend/internal/config"
	"fintrack/backend/internal/models"

	"github.com/go-chi/chi/v5"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	analyzer := ai.NewAnalyzer(cfg.OpenAIAPIKey, cfg.OpenAIModel)
	r := chi.NewRouter()

	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Post("/categorize", func(w http.ResponseWriter, r *http.Request) {
		var req models.CategorizeRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		if req.Text == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "text is required"})
			return
		}
		respondJSON(w, http.StatusOK, analyzer.Categorize(req.Text, req.Amount))
	})

	r.Post("/advice", func(w http.ResponseWriter, r *http.Request) {
		var req ai.AdviceInput
		if !decodeJSON(w, r, &req) {
			return
		}
		out := analyzer.GenerateAdvice(r.Context(), req)
		respondJSON(w, http.StatusOK, out)
	})

	addr := ":" + cfg.AIServicePort
	log.Printf("ai-service started on %s", addr)
	if err := http.ListenAndServe(addr, r); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return false
	}
	return true
}

func respondJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
