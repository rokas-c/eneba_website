package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

type activityItem struct {
	ID           int64            `json:"id"`
	ReportID     int64            `json:"reportId,omitempty"`
	ProductName  string           `json:"productName"`
	Platform     string           `json:"platform"`
	Seller       publicSellerName `json:"seller"`
	Region       string           `json:"region"`
	Price        Money            `json:"price"`
	Currency     string           `json:"currency"`
	ReportStatus string           `json:"reportStatus,omitempty"`
	ReportNote   string           `json:"reportNote,omitempty"`
}

type activityOrder struct {
	OrderID   string         `json:"orderId"`
	Total     Money          `json:"total"`
	Currency  string         `json:"currency"`
	Status    string         `json:"status"`
	CreatedAt time.Time      `json:"createdAt"`
	Items     []activityItem `json:"items"`
}

func accountActivityHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to view your activity"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT o.id, o.total, o.currency, o.order_status, o.created_at,
			i.id, i.product_name, i.platform, i.seller, i.region, i.price, i.currency, COALESCE(r.id, 0), COALESCE(r.status, ''), COALESCE(r.admin_note, '')
			FROM orders o JOIN order_items i ON i.order_id = o.id
			LEFT JOIN purchase_reports r ON r.order_item_id = i.id AND r.user_id = o.user_id
			WHERE o.user_id = $1 ORDER BY o.created_at DESC, i.id`, user.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your activity"})
			return
		}
		defer rows.Close()
		orders := make([]activityOrder, 0)
		orderIndexes := make(map[string]int)
		for rows.Next() {
			var orderID string
			var total Money
			var currency string
			var orderStatus string
			var createdAt time.Time
			var item activityItem
			if err := rows.Scan(&orderID, &total, &currency, &orderStatus, &createdAt, &item.ID, &item.ProductName, &item.Platform,
				&item.Seller, &item.Region, &item.Price, &item.Currency, &item.ReportID, &item.ReportStatus, &item.ReportNote); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your activity"})
				return
			}
			index, exists := orderIndexes[orderID]
			if !exists {
				index = len(orders)
				orderIndexes[orderID] = index
				orders = append(orders, activityOrder{OrderID: orderID, Total: total, Currency: currency, Status: orderStatus, CreatedAt: createdAt, Items: make([]activityItem, 0)})
			}
			orders[index].Items = append(orders[index].Items, item)
		}
		if err := rows.Err(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your activity"})
			return
		}
		writeJSON(w, http.StatusOK, orders)
	}
}

func accountOrderHandler(db *sql.DB, keyCipher *keyCipher) http.HandlerFunc {
	type orderKeyItem struct {
		ID          int64            `json:"id"`
		ProductName string           `json:"productName"`
		Platform    string           `json:"platform"`
		Seller      publicSellerName `json:"seller"`
		Region      string           `json:"region"`
		Price       Money            `json:"price"`
		Currency    string           `json:"currency"`
		Key         string           `json:"key"`
	}
	type orderDetail struct {
		OrderID   string         `json:"orderId"`
		Total     Money          `json:"total"`
		Currency  string         `json:"currency"`
		CreatedAt time.Time      `json:"createdAt"`
		Items     []orderKeyItem `json:"items"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		user, err := userFromRequest(r.Context(), db, r)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to view purchased keys"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
			return
		}
		order := orderDetail{Items: make([]orderKeyItem, 0)}
		rows, err := db.QueryContext(r.Context(), `SELECT o.id,o.total,o.currency,o.created_at,
			i.id,i.product_name,i.platform,i.seller,i.region,i.price,i.currency,i.demo_key,i.key_encrypted
			FROM orders o JOIN order_items i ON i.order_id=o.id
			WHERE o.id=$1 AND o.user_id=$2 AND o.order_status='completed' ORDER BY i.id`, r.PathValue("id"), user.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load order details"})
			return
		}
		defer rows.Close()
		found := false
		for rows.Next() {
			var item orderKeyItem
			var storedKey string
			var encrypted bool
			if err := rows.Scan(&order.OrderID, &order.Total, &order.Currency, &order.CreatedAt,
				&item.ID, &item.ProductName, &item.Platform, &item.Seller, &item.Region, &item.Price, &item.Currency, &storedKey, &encrypted); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load order details"})
				return
			}
			item.Key, err = keyCipher.decrypt(storedKey, encrypted)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "purchased key is unavailable"})
				return
			}
			order.Items = append(order.Items, item)
			found = true
		}
		if err := rows.Err(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load order details"})
			return
		}
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "completed order not found"})
			return
		}
		writeJSON(w, http.StatusOK, order)
	}
}

func reportIssueHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to report an issue"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request struct {
			ItemID    int64  `json:"itemId"`
			IssueType string `json:"issueType"`
			Message   string `json:"message"`
		}
		if err := decoder.Decode(&request); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter report details"})
			return
		}
		request.Message = strings.TrimSpace(request.Message)
		switch request.IssueType {
		case "key_not_working", "wrong_platform", "wrong_region", "missing_item", "other":
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose an issue type"})
			return
		}
		if request.ItemID < 1 || utf8.RuneCountInString(request.Message) < 1 || utf8.RuneCountInString(request.Message) > 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "describe the issue in 1 to 1000 characters"})
			return
		}
		var orderID string
		err = db.QueryRowContext(r.Context(), `SELECT o.id FROM orders o JOIN order_items i ON i.order_id = o.id
			WHERE i.id = $1 AND o.user_id = $2`, request.ItemID, user.ID).Scan(&orderID)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "purchase item not found"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify purchase"})
			return
		}
		var reportID int64
		err = db.QueryRowContext(r.Context(), `INSERT INTO purchase_reports (order_id, order_item_id, user_id, issue_type, message)
			VALUES ($1, $2, $3, $4, $5) ON CONFLICT (order_item_id) DO NOTHING RETURNING id`,
			orderID, request.ItemID, user.ID, request.IssueType, request.Message).Scan(&reportID)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "an issue was already reported for this item"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save your report"})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": reportID, "status": "open"})
	}
}

func requestRefundHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to continue"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
			return
		}
		var request struct {
			OrderID string `json:"orderId"`
			Reason  string `json:"reason"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4*1024)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter an order ID and reason"})
			return
		}
		request.OrderID = strings.TrimSpace(request.OrderID)
		request.Reason = strings.TrimSpace(request.Reason)
		if len(request.OrderID) > 80 || utf8.RuneCountInString(request.Reason) < 1 || utf8.RuneCountInString(request.Reason) > 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter an order ID and a reason under 1000 characters"})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not submit refund request"})
			return
		}
		defer tx.Rollback()
		var eligibleOrder string
		err = tx.QueryRowContext(r.Context(), `SELECT id FROM orders WHERE id=$1 AND user_id=$2 AND order_status='completed' FOR UPDATE`, request.OrderID, user.ID).Scan(&eligibleOrder)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "completed order not found"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify order"})
			return
		}
		var id int64
		err = tx.QueryRowContext(r.Context(), `INSERT INTO refund_requests (order_id,user_id,reason) VALUES ($1,$2,$3) RETURNING id`, eligibleOrder, user.ID, request.Reason).Scan(&id)
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "a refund request already exists for this order, or the request could not be saved"})
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not submit refund request"})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": id, "orderId": request.OrderID, "status": "pending"})
	}
}

func changePasswordHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to update settings"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request struct {
			CurrentPassword string `json:"currentPassword"`
			NewPassword     string `json:"newPassword"`
		}
		if err := decoder.Decode(&request); err != nil || len(request.CurrentPassword) == 0 || len(request.CurrentPassword) > 72 ||
			utf8.RuneCountInString(request.NewPassword) < 8 || len(request.NewPassword) > 72 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter your current password and a new password of at least 8 characters"})
			return
		}
		var currentHash string
		if err := db.QueryRowContext(r.Context(), `SELECT password_hash FROM users WHERE id = $1`, user.ID).Scan(&currentHash); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your current password"})
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(request.CurrentPassword)) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "current password is incorrect"})
			return
		}
		newHash, err := bcrypt.GenerateFromPassword([]byte(request.NewPassword), bcrypt.DefaultCost)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update password"})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update password"})
			return
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(r.Context(), `UPDATE users SET password_hash = $1 WHERE id = $2`, string(newHash), user.ID); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update password"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id = $1`, user.ID); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not revoke existing sessions"})
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update password"})
			return
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secureCookie(r), SameSite: http.SameSiteLaxMode})
		writeJSON(w, http.StatusOK, map[string]string{"status": "password updated"})
	}
}
