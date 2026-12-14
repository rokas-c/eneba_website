package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type adminReport struct {
	ID        int64            `json:"id"`
	OrderID   string           `json:"orderId"`
	Buyer     string           `json:"buyer"`
	Product   string           `json:"product"`
	Platform  string           `json:"platform"`
	Seller    publicSellerName `json:"seller"`
	Region    string           `json:"region"`
	Price     Money            `json:"price"`
	Currency  string           `json:"currency"`
	IssueType string           `json:"issueType"`
	Message   string           `json:"message"`
	Status    string           `json:"status"`
	AdminNote string           `json:"adminNote"`
	CreatedAt time.Time        `json:"createdAt"`
	UpdatedAt time.Time        `json:"updatedAt"`
}

func adminReportsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		status := r.URL.Query().Get("status")
		if status == "all" {
			status = ""
		}
		if status != "" && status != "open" && status != "in_review" && status != "resolved" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid ticket status"})
			return
		}
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(query) > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "search is too long"})
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT r.id, r.order_id, u.email, i.product_name, i.platform, i.seller,
			i.region, i.price, i.currency, r.issue_type, r.message, r.status, r.admin_note, r.created_at, r.updated_at
			FROM purchase_reports r JOIN users u ON u.id = r.user_id JOIN order_items i ON i.id = r.order_item_id
			WHERE ($1 = '' OR r.status = $1) AND ($2 = '' OR r.order_id ILIKE '%' || $2 || '%'
				OR u.email ILIKE '%' || $2 || '%' OR i.product_name ILIKE '%' || $2 || '%'
				OR CAST(r.id AS TEXT) ILIKE '%' || $2 || '%')
			ORDER BY CASE r.status WHEN 'open' THEN 0 WHEN 'in_review' THEN 1 ELSE 2 END, r.created_at DESC
			LIMIT 200`, status, query)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load support tickets"})
			return
		}
		defer rows.Close()
		reports := make([]adminReport, 0)
		for rows.Next() {
			var report adminReport
			if err := rows.Scan(&report.ID, &report.OrderID, &report.Buyer, &report.Product, &report.Platform, &report.Seller,
				&report.Region, &report.Price, &report.Currency, &report.IssueType, &report.Message, &report.Status,
				&report.AdminNote, &report.CreatedAt, &report.UpdatedAt); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load support tickets"})
				return
			}
			reports = append(reports, report)
		}
		if err := rows.Err(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load support tickets"})
			return
		}
		writeJSON(w, http.StatusOK, reports)
	}
}

func updateAdminReportHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAdmin(w, r, db)
		if !ok {
			return
		}
		reportID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || reportID < 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid ticket id"})
			return
		}
		var request struct {
			Status string `json:"status"`
			Note   string `json:"note"`
		}
		if err := decodeStrictJSON(w, r, &request, 16*1024); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter ticket updates"})
			return
		}
		request.Note = strings.TrimSpace(request.Note)
		if (request.Status != "open" && request.Status != "in_review" && request.Status != "resolved") || utf8.RuneCountInString(request.Note) > 2000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose a valid status and keep the note under 2000 characters"})
			return
		}
		result, err := db.ExecContext(r.Context(), `UPDATE purchase_reports SET status = $1, admin_note = $2,
			resolved_by = CASE WHEN $1 = 'resolved' THEN CAST($3 AS BIGINT) ELSE NULL::BIGINT END, updated_at = NOW()
			WHERE id = $4`, request.Status, request.Note, admin.ID, reportID)
		if err != nil {
			log.Printf("update support ticket %d failed", reportID)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update ticket"})
			return
		}
		updated, err := result.RowsAffected()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not confirm ticket update"})
			return
		}
		if updated == 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "ticket not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": reportID, "status": request.Status})
	}
}

func requireAdmin(w http.ResponseWriter, r *http.Request, db *sql.DB) (Account, bool) {
	user, err := userFromRequest(r.Context(), db, r)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to continue"})
		return Account{}, false
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
		return Account{}, false
	}
	if user.Role != "admin" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin access required"})
		return Account{}, false
	}
	return user, true
}

func auditAdmin(ctx context.Context, tx *sql.Tx, admin Account, action, entity, id, details string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO admin_audit_logs (admin_id, action, entity_type, entity_id, details) VALUES ($1,$2,$3,$4,$5)`, admin.ID, action, entity, id, details)
	return err
}

func pageParams(r *http.Request) (int, int, string) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit < 1 || limit > 100 {
		limit = 25
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset, strings.TrimSpace(r.URL.Query().Get("q"))
}

func adminOverviewHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		var result = map[string]any{}
		queries := map[string]string{
			"revenue": `SELECT COALESCE(SUM(total),0.00)::text FROM orders WHERE order_status='completed'`,
			"orders":  `SELECT COUNT(*) FROM orders`, "pendingOrders": `SELECT COUNT(*) FROM orders WHERE order_status='pending'`, "users": `SELECT COUNT(*) FROM users`,
			"sellers":  `SELECT COUNT(*) FROM users WHERE role='key_seller' AND account_status='active'`,
			"products": `SELECT COUNT(*) FROM products`, "pendingRefunds": `SELECT COUNT(*) FROM refund_requests WHERE status='pending'`,
			"pendingProducts": `SELECT COUNT(*) FROM products WHERE moderation_status='pending'`,
		}
		for key, query := range queries {
			var n int64
			if key == "revenue" {
				var revenue string
				if err := db.QueryRowContext(r.Context(), query).Scan(&revenue); err != nil {
					writeJSON(w, 500, map[string]string{"error": "could not load revenue"})
					return
				}
				result[key] = revenue
				continue
			}
			if err := db.QueryRowContext(r.Context(), query).Scan(&n); err != nil {
				writeJSON(w, 500, map[string]string{"error": "could not load dashboard"})
				return
			}
			result[key] = n
		}
		period := r.URL.Query().Get("range")
		var chartQuery string
		switch period {
		case "weekly":
			chartQuery = `SELECT TO_CHAR(day,'YYYY-MM-DD'),COALESCE(SUM(total),0.00)::text FROM generate_series(DATE_TRUNC('week',CURRENT_DATE)::date - INTERVAL '11 weeks',DATE_TRUNC('week',CURRENT_DATE)::date,INTERVAL '1 week') day LEFT JOIN orders ON DATE_TRUNC('week',orders.created_at)=day AND order_status='completed' GROUP BY day ORDER BY day`
		case "monthly":
			chartQuery = `SELECT TO_CHAR(day,'YYYY-MM-DD'),COALESCE(SUM(total),0.00)::text FROM generate_series(DATE_TRUNC('month',CURRENT_DATE)::date - INTERVAL '11 months',DATE_TRUNC('month',CURRENT_DATE)::date,INTERVAL '1 month') day LEFT JOIN orders ON DATE_TRUNC('month',orders.created_at)=day AND order_status='completed' GROUP BY day ORDER BY day`
		default:
			chartQuery = `SELECT TO_CHAR(day,'YYYY-MM-DD'),COALESCE(SUM(total),0.00)::text FROM generate_series(CURRENT_DATE - 6,CURRENT_DATE,INTERVAL '1 day') day LEFT JOIN orders ON DATE(orders.created_at)=DATE(day) AND order_status='completed' GROUP BY day ORDER BY day`
			period = "daily"
		}
		rows, err := db.QueryContext(r.Context(), chartQuery)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load revenue chart"})
			return
		}
		chart := make([]map[string]any, 0)
		for rows.Next() {
			var day string
			var value string
			if rows.Scan(&day, &value) == nil {
				chart = append(chart, map[string]any{"date": day, "revenue": value})
			}
		}
		rows.Close()
		result["revenueSeries"] = chart
		result["revenueRange"] = period
		lists := map[string]string{
			"recentOrders":   `SELECT id,email,total,currency,order_status,created_at FROM orders ORDER BY created_at DESC LIMIT 5`,
			"recentUsers":    `SELECT id,email,role,created_at FROM users ORDER BY created_at DESC LIMIT 5`,
			"topProducts":    `SELECT oi.product_name,COUNT(*) AS sales FROM order_items oi JOIN orders o ON o.id=oi.order_id WHERE o.order_status='completed' GROUP BY oi.product_name ORDER BY sales DESC,oi.product_name LIMIT 5`,
			"latestActivity": `SELECT action,entity_type,entity_id,created_at FROM admin_audit_logs ORDER BY created_at DESC LIMIT 5`,
		}
		for key, query := range lists {
			items, err := dashboardRows(r.Context(), db, query)
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": "could not load dashboard details"})
				return
			}
			result[key] = items
		}
		writeJSON(w, 200, result)
	}
}

func dashboardRows(ctx context.Context, db *sql.DB, query string) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(cols))
		dest := make([]any, len(cols))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		item := make(map[string]any, len(cols))
		for i, col := range cols {
			if b, ok := values[i].([]byte); ok {
				item[col] = string(b)
			} else {
				item[col] = values[i]
			}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func adminUsersHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		limit, offset, q := pageParams(r)
		role := r.URL.Query().Get("role")
		status := r.URL.Query().Get("status")
		rows, err := db.QueryContext(r.Context(), `SELECT u.id,u.email,u.role,u.account_status,u.created_at,COUNT(DISTINCT o.id) FROM users u LEFT JOIN orders o ON o.user_id=u.id WHERE ($1='' OR u.email ILIKE '%'||$1||'%' OR CAST(u.id AS TEXT) ILIKE '%'||$1||'%') AND ($2='' OR u.role=$2) AND ($3='' OR u.account_status=$3) GROUP BY u.id ORDER BY u.created_at DESC LIMIT $4 OFFSET $5`, q, role, status, limit, offset)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load users"})
			return
		}
		defer rows.Close()
		out := make([]map[string]any, 0)
		for rows.Next() {
			var id, count int64
			var email, role, status string
			var created time.Time
			if rows.Scan(&id, &email, &role, &status, &created, &count) != nil {
				continue
			}
			out = append(out, map[string]any{"id": id, "email": email, "role": role, "status": status, "createdAt": created, "orderCount": count})
		}
		writeJSON(w, 200, out)
	}
}

func updateAdminUserHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAdmin(w, r, db)
		if !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeJSON(w, 400, map[string]string{"error": "invalid user id"})
			return
		}
		var body struct {
			Role   string `json:"role"`
			Status string `json:"status"`
		}
		if decodeStrictJSON(w, r, &body, 16*1024) != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid update"})
			return
		}
		if body.Role != "buyer" && body.Role != "key_seller" && body.Role != "support" && body.Role != "admin" || body.Status != "active" && body.Status != "suspended" {
			writeJSON(w, 400, map[string]string{"error": "invalid role or status"})
			return
		}
		if id == admin.ID && body.Role != "admin" {
			writeJSON(w, 400, map[string]string{"error": "you cannot remove your own admin access"})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update user"})
			return
		}
		defer tx.Rollback()
		res, err := tx.ExecContext(r.Context(), `UPDATE users SET role=$1,account_status=$2 WHERE id=$3`, body.Role, body.Status, id)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update user"})
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			writeJSON(w, 404, map[string]string{"error": "user not found"})
			return
		}
		if _, err = tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id=$1 AND $2='suspended'`, id, body.Status); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update user sessions"})
			return
		}
		if err = auditAdmin(r.Context(), tx, admin, "user_updated", "user", strconv.FormatInt(id, 10), "role="+body.Role+", status="+body.Status); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not record admin action"})
			return
		}
		if tx.Commit() != nil {
			writeJSON(w, 500, map[string]string{"error": "could not save user update"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "updated"})
	}
}

func adminProductsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		limit, offset, q := pageParams(r)
		status := r.URL.Query().Get("status")
		rows, err := db.QueryContext(r.Context(), `SELECT p.slug,p.name,p.platform,p.region,p.moderation_status,COALESCE((SELECT string_agg(DISTINCT o.seller, ', ') FROM public_offers o WHERE o.product_slug=p.slug),''),p.price,p.currency FROM products p WHERE ($1='' OR p.name ILIKE '%'||$1||'%' OR p.slug ILIKE '%'||$1||'%') AND ($2='' OR p.moderation_status=$2) ORDER BY p.name LIMIT $3 OFFSET $4`, q, status, limit, offset)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load products"})
			return
		}
		defer rows.Close()
		out := make([]map[string]any, 0)
		for rows.Next() {
			var slug, name, platform, region, status, seller string
			var price Money
			var currency string
			if rows.Scan(&slug, &name, &platform, &region, &status, &seller, &price, &currency) == nil {
				out = append(out, map[string]any{"slug": slug, "name": name, "platform": platform, "region": region, "status": status, "seller": seller, "price": price, "currency": currency})
			}
		}
		writeJSON(w, 200, out)
	}
}

func updateAdminProductHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAdmin(w, r, db)
		if !ok {
			return
		}
		slug := r.PathValue("slug")
		var body struct {
			Status string `json:"status"`
		}
		if decodeStrictJSON(w, r, &body, 16*1024) != nil || body.Status != "approved" && body.Status != "pending" && body.Status != "rejected" {
			writeJSON(w, 400, map[string]string{"error": "choose a valid moderation status"})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update product"})
			return
		}
		defer tx.Rollback()
		res, err := tx.ExecContext(r.Context(), `UPDATE products SET moderation_status=$1 WHERE slug=$2`, body.Status, slug)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update product"})
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			writeJSON(w, 404, map[string]string{"error": "product not found"})
			return
		}
		if err = auditAdmin(r.Context(), tx, admin, "product_moderated", "product", slug, "status="+body.Status); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not record admin action"})
			return
		}
		if tx.Commit() != nil {
			writeJSON(w, 500, map[string]string{"error": "could not save product update"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "updated"})
	}
}

func adminOrdersHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		limit, offset, q := pageParams(r)
		rows, err := db.QueryContext(r.Context(), `SELECT o.id,o.email,o.total,o.currency,o.order_status,o.payment_status,o.created_at,COALESCE(string_agg(DISTINCT i.product_name,', '),'') FROM orders o LEFT JOIN order_items i ON i.order_id=o.id WHERE ($1='' OR o.id ILIKE '%'||$1||'%' OR o.email ILIKE '%'||$1||'%' OR i.product_name ILIKE '%'||$1||'%') GROUP BY o.id ORDER BY o.created_at DESC LIMIT $2 OFFSET $3`, q, limit, offset)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load orders"})
			return
		}
		defer rows.Close()
		out := make([]map[string]any, 0)
		for rows.Next() {
			var id, email, status, payment, items, currency string
			var total Money
			var created time.Time
			if rows.Scan(&id, &email, &total, &currency, &status, &payment, &created, &items) == nil {
				out = append(out, map[string]any{"id": id, "customer": email, "total": total, "currency": currency, "status": status, "paymentStatus": payment, "createdAt": created, "items": items})
			}
		}
		writeJSON(w, 200, out)
	}
}

func cancelAdminOrderHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAdmin(w, r, db)
		if !ok {
			return
		}
		id := r.PathValue("id")
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not cancel order"})
			return
		}
		defer tx.Rollback()
		var buyerID int64
		if err := tx.QueryRowContext(r.Context(), `SELECT user_id FROM orders WHERE id=$1 AND order_status='completed'`, id).Scan(&buyerID); err != nil {
			writeJSON(w, 409, map[string]string{"error": "order was not found or cannot be cancelled"})
			return
		}
		if err := reverseCompletedOrder(r.Context(), tx, id, buyerID, "cancelled"); err != nil {
			if errors.Is(err, errWalletLimit) {
				writeJSON(w, 409, map[string]string{"error": "refund would exceed the buyer wallet limit"})
				return
			}
			if errors.Is(err, errSellerInsufficientFunds) {
				writeJSON(w, 409, map[string]string{"error": "cannot cancel because a seller no longer has enough wallet balance to reverse the proceeds"})
			} else if errors.Is(err, errOrderNotReversible) {
				writeJSON(w, 409, map[string]string{"error": "order was not found or cannot be cancelled"})
			} else {
				writeJSON(w, 500, map[string]string{"error": "could not cancel order"})
			}
			return
		}
		refundRows, err := tx.QueryContext(r.Context(), `UPDATE refund_requests SET status='rejected',admin_note='Order cancelled by admin',resolved_by=$1,updated_at=NOW() WHERE order_id=$2 AND status='pending' RETURNING id`, admin.ID, id)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update pending refund requests"})
			return
		}
		refundIDs := make([]int64, 0)
		for refundRows.Next() {
			var refundID int64
			if err := refundRows.Scan(&refundID); err != nil {
				refundRows.Close()
				writeJSON(w, 500, map[string]string{"error": "could not update pending refund requests"})
				return
			}
			refundIDs = append(refundIDs, refundID)
		}
		if err := refundRows.Err(); err != nil {
			refundRows.Close()
			writeJSON(w, 500, map[string]string{"error": "could not update pending refund requests"})
			return
		}
		if err := refundRows.Close(); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update pending refund requests"})
			return
		}
		for _, refundID := range refundIDs {
			if err := enqueueJobTx(r.Context(), tx, jobRefundNotification, map[string]int64{"refundId": refundID}, 10, "refund:"+strconv.FormatInt(refundID, 10)+":rejected"); err != nil {
				writeJSON(w, 500, map[string]string{"error": "could not queue refund notification"})
				return
			}
		}
		if err = auditAdmin(r.Context(), tx, admin, "order_cancelled", "order", id, "cancelled from admin dashboard"); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not record admin action"})
			return
		}
		if tx.Commit() != nil {
			writeJSON(w, 500, map[string]string{"error": "could not save cancellation"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "cancelled"})
	}
}

func adminRefundsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		limit, offset, q := pageParams(r)
		status := r.URL.Query().Get("status")
		rows, err := db.QueryContext(r.Context(), `SELECT rr.id,rr.order_id,u.email,rr.reason,rr.status,rr.admin_note,rr.created_at FROM refund_requests rr JOIN users u ON u.id=rr.user_id WHERE ($1='' OR rr.status=$1) AND ($2='' OR rr.order_id ILIKE '%'||$2||'%' OR u.email ILIKE '%'||$2||'%' OR rr.reason ILIKE '%'||$2||'%') ORDER BY rr.created_at DESC LIMIT $3 OFFSET $4`, status, q, limit, offset)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load refunds"})
			return
		}
		defer rows.Close()
		out := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var order, email, reason, status, note string
			var created time.Time
			if rows.Scan(&id, &order, &email, &reason, &status, &note, &created) == nil {
				out = append(out, map[string]any{"id": id, "orderId": order, "customer": email, "reason": reason, "status": status, "note": note, "createdAt": created})
			}
		}
		writeJSON(w, 200, out)
	}
}

func updateAdminRefundHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAdmin(w, r, db)
		if !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		var body struct {
			Status string `json:"status"`
			Note   string `json:"note"`
		}
		if err != nil || id < 1 || decodeStrictJSON(w, r, &body, 16*1024) != nil || (body.Status != "approved" && body.Status != "rejected") || utf8.RuneCountInString(body.Note) > 2000 {
			writeJSON(w, 400, map[string]string{"error": "invalid refund decision"})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update refund"})
			return
		}
		defer tx.Rollback()
		_, err = decideRefundTx(r.Context(), tx, id, admin.ID, body.Status, strings.TrimSpace(body.Note))
		if errors.Is(err, errWalletLimit) {
			writeJSON(w, 409, map[string]string{"error": "refund would exceed the buyer wallet limit"})
			return
		}
		if errors.Is(err, errSellerInsufficientFunds) {
			writeJSON(w, 409, map[string]string{"error": "cannot approve refund because a seller no longer has enough wallet balance to reverse the proceeds"})
			return
		}
		if errors.Is(err, errOrderNotReversible) {
			writeJSON(w, 409, map[string]string{"error": "order was not found or is no longer eligible for refund"})
			return
		}
		if errors.Is(err, errRefundAlreadyResolved) {
			writeJSON(w, 409, map[string]string{"error": "refund was not found or has already been resolved"})
			return
		}
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update refund"})
			return
		}
		if err = auditAdmin(r.Context(), tx, admin, "refund_"+body.Status, "refund", strconv.FormatInt(id, 10), strings.TrimSpace(body.Note)); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not record admin action"})
			return
		}
		if err = enqueueJobTx(r.Context(), tx, jobRefundNotification, map[string]int64{"refundId": id}, 10, "refund:"+strconv.FormatInt(id, 10)+":"+body.Status); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not queue refund notification"})
			return
		}
		if tx.Commit() != nil {
			writeJSON(w, 500, map[string]string{"error": "could not save refund decision"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": body.Status})
	}
}

func adminAuditHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		limit, offset, q := pageParams(r)
		rows, err := db.QueryContext(r.Context(), `SELECT l.id,COALESCE(u.email,'deleted admin'),l.action,l.entity_type,l.entity_id,l.details,l.created_at FROM admin_audit_logs l LEFT JOIN users u ON u.id=l.admin_id WHERE ($1='' OR l.action ILIKE '%'||$1||'%' OR l.entity_type ILIKE '%'||$1||'%' OR l.entity_id ILIKE '%'||$1||'%' OR l.details ILIKE '%'||$1||'%') ORDER BY l.created_at DESC LIMIT $2 OFFSET $3`, q, limit, offset)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load activity"})
			return
		}
		defer rows.Close()
		out := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var admin, action, entity, entityID, details string
			var created time.Time
			if rows.Scan(&id, &admin, &action, &entity, &entityID, &details, &created) == nil {
				out = append(out, map[string]any{"id": id, "admin": admin, "action": action, "entity": entity, "entityId": entityID, "details": details, "createdAt": created})
			}
		}
		writeJSON(w, 200, out)
	}
}
