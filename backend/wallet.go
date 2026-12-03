package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"time"
)

type walletTransaction struct {
	Kind      string    `json:"kind"`
	Amount    float64   `json:"amount"`
	CreatedAt time.Time `json:"createdAt"`
}

type walletResponse struct {
	Balance      float64             `json:"balance"`
	Transactions []walletTransaction `json:"transactions"`
}

func walletHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to view your balance"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your balance"})
			return
		}
		response := walletResponse{Balance: user.Balance, Transactions: make([]walletTransaction, 0)}
		rows, err := db.QueryContext(r.Context(), `SELECT kind, amount, created_at FROM wallet_transactions
			WHERE user_id = $1 ORDER BY created_at DESC, id DESC LIMIT 20`, user.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load wallet history"})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var transaction walletTransaction
			if err := rows.Scan(&transaction.Kind, &transaction.Amount, &transaction.CreatedAt); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load wallet history"})
				return
			}
			response.Transactions = append(response.Transactions, transaction)
		}
		if err := rows.Err(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load wallet history"})
			return
		}
		writeJSON(w, http.StatusOK, response)
	}
}

func demoDepositHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to add balance"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request struct {
			Amount float64 `json:"amount"`
		}
		if err := decoder.Decode(&request); err != nil || math.IsNaN(request.Amount) || math.IsInf(request.Amount, 0) ||
			request.Amount < 5 || request.Amount > 500 || math.Round(request.Amount*100) != request.Amount*100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose a demo top-up between €5 and €500, to the nearest cent"})
			return
		}
		bonus := math.Round(request.Amount*20) / 100
		credit := request.Amount + bonus
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not add demo balance"})
			return
		}
		defer tx.Rollback()
		var balance float64
		if err := tx.QueryRowContext(r.Context(), `UPDATE users SET balance = balance + $1 WHERE id = $2 RETURNING balance`, credit, user.ID).Scan(&balance); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not add demo balance"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO wallet_transactions (user_id, kind, amount) VALUES ($1, 'demo_deposit', $2)`, user.ID, request.Amount); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save wallet transaction"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO wallet_transactions (user_id, kind, amount) VALUES ($1, 'top_up_bonus', $2)`, user.ID, bonus); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save bonus transaction"})
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not add demo balance"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]float64{"balance": balance, "deposit": request.Amount, "bonus": bonus, "credited": credit})
	}
}
