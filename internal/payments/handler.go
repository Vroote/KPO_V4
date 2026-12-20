package payments

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/lib/pq"

	"vyshmarket/internal/api"
	"vyshmarket/internal/outbox"
)

const Schema = `
CREATE TABLE IF NOT EXISTS accounts (
	user_id TEXT PRIMARY KEY,
	balance BIGINT NOT NULL DEFAULT 0 CHECK (balance >= 0)
);
CREATE TABLE IF NOT EXISTS inbox (
	order_id BIGINT PRIMARY KEY
);
` + outbox.Schema

type Account struct {
	UserID  string `json:"user_id"`
	Balance int64  `json:"balance"`
}

type handler struct {
	db *sql.DB
}

func NewHandler(db *sql.DB) http.Handler {
	h := handler{db: db}
	mux := api.NewMux()
	mux.HandleFunc("POST /accounts", h.create)
	mux.HandleFunc("POST /accounts/top-up", h.topUp)
	mux.HandleFunc("GET /accounts/balance", h.balance)
	return mux
}

func (h handler) create(w http.ResponseWriter, r *http.Request) {
	userID, ok := api.UserID(w, r)
	if !ok {
		return
	}

	account := Account{UserID: userID}
	err := h.db.QueryRowContext(r.Context(), `
		INSERT INTO accounts (user_id) VALUES ($1)
		ON CONFLICT (user_id) DO NOTHING
		RETURNING balance
	`, userID).Scan(&account.Balance)
	if errors.Is(err, sql.ErrNoRows) {
		api.Error(w, http.StatusConflict, "account already exists")
		return
	}
	if err != nil {
		api.InternalError(w, err)
		return
	}
	api.JSON(w, http.StatusCreated, account)
}

func (h handler) topUp(w http.ResponseWriter, r *http.Request) {
	userID, ok := api.UserID(w, r)
	if !ok {
		return
	}
	var body struct {
		Amount int64 `json:"amount"`
	}
	if !api.DecodeJSON(w, r, &body) || !api.ValidateAmount(w, body.Amount) {
		return
	}

	account := Account{UserID: userID}
	err := h.db.QueryRowContext(r.Context(), `
		UPDATE accounts SET balance = balance + $2 WHERE user_id = $1 RETURNING balance
	`, userID, body.Amount).Scan(&account.Balance)
	if errors.Is(err, sql.ErrNoRows) {
		api.Error(w, http.StatusNotFound, "account not found")
		return
	}
	var pgErr *pq.Error
	if errors.As(err, &pgErr) && pgErr.Code == "22003" {
		api.Error(w, http.StatusBadRequest, "balance limit exceeded")
		return
	}
	if err != nil {
		api.InternalError(w, err)
		return
	}
	api.JSON(w, http.StatusOK, account)
}

func (h handler) balance(w http.ResponseWriter, r *http.Request) {
	userID, ok := api.UserID(w, r)
	if !ok {
		return
	}

	account := Account{UserID: userID}
	err := h.db.QueryRowContext(r.Context(), `
		SELECT balance FROM accounts WHERE user_id = $1
	`, userID).Scan(&account.Balance)
	if errors.Is(err, sql.ErrNoRows) {
		api.Error(w, http.StatusNotFound, "account not found")
		return
	}
	if err != nil {
		api.InternalError(w, err)
		return
	}
	api.JSON(w, http.StatusOK, account)
}
