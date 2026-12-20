package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func Error(w http.ResponseWriter, status int, message string) {
	JSON(w, status, map[string]string{"error": message})
}

func InternalError(w http.ResponseWriter, err error) {
	log.Printf("request failed: %v", err)
	Error(w, http.StatusInternalServerError, "internal server error")
}

func UserID(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID := strings.TrimSpace(r.Header.Get("X-User-Id"))
	if userID == "" {
		Error(w, http.StatusBadRequest, "X-User-Id is required")
		return "", false
	}
	return userID, true
}

func DecodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if decoder.Decode(target) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		Error(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func ValidateAmount(w http.ResponseWriter, amount int64) bool {
	if amount <= 0 {
		Error(w, http.StatusBadRequest, "amount must be a positive integer in kopecks")
		return false
	}
	return true
}

func NewMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return mux
}

func Env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func Serve(service string, handler http.Handler) error {
	server := &http.Server{
		Addr:              Env("ADDR", ":8080"),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	log.Printf("%s listening on %s", service, server.Addr)
	return server.ListenAndServe()
}
