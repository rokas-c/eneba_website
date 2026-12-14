package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var reviewEmail = regexp.MustCompile(`[^\s@]+@[^\s@]+`)

type productReview struct {
	ID        int64     `json:"id"`
	Reviewer  string    `json:"reviewer"`
	Rating    int       `json:"rating"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

func productReviewsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		var exists bool
		if err := db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM products WHERE slug=$1 AND moderation_status='approved')`, slug).Scan(&exists); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load reviews"})
			return
		}
		if !exists {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "product not found"})
			return
		}
		var average sql.NullFloat64
		var count int64
		if err := db.QueryRowContext(r.Context(), `SELECT AVG(rating),COUNT(*) FROM product_reviews WHERE product_slug=$1`, slug).Scan(&average, &count); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load reviews"})
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT id,rating,title,body,created_at FROM product_reviews WHERE product_slug=$1 ORDER BY created_at DESC,id DESC LIMIT 100`, slug)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load reviews"})
			return
		}
		defer rows.Close()
		reviews := make([]productReview, 0)
		for rows.Next() {
			var review productReview
			if err := rows.Scan(&review.ID, &review.Rating, &review.Title, &review.Body, &review.CreatedAt); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read reviews"})
				return
			}
			review.Reviewer = "Verified buyer"
			review.Title = reviewEmail.ReplaceAllString(review.Title, "[redacted]")
			review.Body = reviewEmail.ReplaceAllString(review.Body, "[redacted]")
			reviews = append(reviews, review)
		}
		if rows.Err() != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read reviews"})
			return
		}
		purchases := make([]map[string]any, 0)
		user, authErr := userFromRequest(r.Context(), db, r)
		signedIn := authErr == nil
		if authErr != nil && !errors.Is(authErr, sql.ErrNoRows) {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
			return
		}
		if authErr == nil {
			purchaseRows, err := db.QueryContext(r.Context(), `SELECT i.id,o.id,o.created_at FROM order_items i JOIN orders o ON o.id=i.order_id
				WHERE i.product_slug=$1 AND o.user_id=$2 AND o.order_status='completed'
				AND NOT EXISTS(SELECT 1 FROM product_reviews pr WHERE pr.order_item_id=i.id)
				ORDER BY o.created_at DESC,i.id`, slug, user.ID)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not check purchase eligibility"})
				return
			}
			for purchaseRows.Next() {
				var itemID int64
				var orderID string
				var purchasedAt time.Time
				if err := purchaseRows.Scan(&itemID, &orderID, &purchasedAt); err != nil {
					purchaseRows.Close()
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not check purchase eligibility"})
					return
				}
				purchases = append(purchases, map[string]any{"itemId": itemID, "orderId": orderID, "purchasedAt": purchasedAt})
			}
			if err := purchaseRows.Err(); err != nil {
				purchaseRows.Close()
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not check purchase eligibility"})
				return
			}
			purchaseRows.Close()
		}
		var averageValue any
		if average.Valid {
			averageValue = average.Float64
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"averageRating": averageValue, "reviewCount": count, "reviews": reviews, "eligiblePurchases": purchases, "signedIn": signedIn})
	}
}

func createProductReviewHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to review a purchase"})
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
			ItemID int64  `json:"itemId"`
			Rating int    `json:"rating"`
			Title  string `json:"title"`
			Body   string `json:"body"`
		}
		if err := decoder.Decode(&request); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter your review details"})
			return
		}
		request.Title = strings.TrimSpace(request.Title)
		request.Body = strings.TrimSpace(request.Body)
		if reviewEmail.MatchString(request.Title) || reviewEmail.MatchString(request.Body) {
			writeJSON(w, 400, map[string]string{"error": "remove email addresses from the public review"})
			return
		}
		if request.ItemID < 1 || request.Rating < 1 || request.Rating > 5 || utf8.RuneCountInString(request.Title) < 1 || utf8.RuneCountInString(request.Title) > 100 || utf8.RuneCountInString(request.Body) < 1 || utf8.RuneCountInString(request.Body) > 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose 1–5 stars and enter a title and review between 1 and 1000 characters"})
			return
		}
		slug := r.PathValue("slug")
		var reviewID int64
		err = db.QueryRowContext(r.Context(), `INSERT INTO product_reviews(order_item_id,order_id,product_slug,user_id,rating,title,body)
			SELECT i.id,o.id,i.product_slug,o.user_id,$4,$5,$6 FROM order_items i JOIN orders o ON o.id=i.order_id
			WHERE i.id=$1 AND i.product_slug=$2 AND o.user_id=$3 AND o.order_status='completed'
			ON CONFLICT(order_item_id) DO NOTHING RETURNING id`, request.ItemID, slug, user.ID, request.Rating, request.Title, request.Body).Scan(&reviewID)
		if errors.Is(err, sql.ErrNoRows) {
			var eligible bool
			checkErr := db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM order_items i JOIN orders o ON o.id=i.order_id
				WHERE i.id=$1 AND i.product_slug=$2 AND o.user_id=$3 AND o.order_status='completed')`, request.ItemID, slug, user.ID).Scan(&eligible)
			if checkErr != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify purchase"})
			} else if eligible {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "you already reviewed this purchase"})
			} else {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "reviews are available after a completed purchase"})
			}
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save your review"})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": reviewID, "status": "published"})
	}
}
