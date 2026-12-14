package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

type walletTransaction struct {
	Kind      string    `json:"kind"`
	Amount    Money     `json:"amount"`
	CreatedAt time.Time `json:"createdAt"`
}

type walletResponse struct {
	Balance      Money               `json:"balance"`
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

var errWalletLimit = errors.New("wallet balance limit exceeded")

// Test the limit in the UPDATE so concurrent credits cannot both spend the remaining capacity.
func creditWallet(ctx context.Context, tx *sql.Tx, userID int64, amount Money) (Money, error) {
	if amount < 0 || amount > maxMoney {
		return 0, invalidMoney
	}
	var balance Money
	err := tx.QueryRowContext(ctx, `UPDATE users SET balance=balance+$1 WHERE id=$2 AND balance <= $3 RETURNING balance`, amount, userID, maxMoney-amount).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errWalletLimit
	}
	return balance, err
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
			Amount Money `json:"amount"`
		}
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF || request.Amount < 500 || request.Amount > 50_000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose a demo top-up between €5 and €500, to the nearest cent"})
			return
		}
		bonus := topUpBonus(request.Amount)
		credit := request.Amount + bonus
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not add demo balance"})
			return
		}
		defer tx.Rollback()
		balance, err := creditWallet(r.Context(), tx, user.ID, credit)
		if errors.Is(err, errWalletLimit) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "wallet balance limit exceeded"})
			return
		} else if err != nil {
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
		writeJSON(w, http.StatusOK, map[string]Money{"balance": balance, "deposit": request.Amount, "bonus": bonus, "credited": credit})
	}
}
