package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

type sellerListingRequest struct {
	ProductSlug string `json:"productSlug"`
	Region      string `json:"region"`
	Price       Money  `json:"price"`
	KeyCodes    string `json:"keyCodes"`
}

type sellerListing struct {
	ID       string `json:"id"`
	Product  string `json:"product"`
	Platform string `json:"platform"`
	Region   string `json:"region"`
	Price    Money  `json:"price"`
	Currency string `json:"currency"`
	Delivery string `json:"delivery"`
	Quantity int    `json:"quantity"`
}

func sellerListingsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := requireKeySeller(w, r, db)
		if !ok {
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT o.id, p.name, p.platform, o.region, o.price, o.currency, o.delivery,
			(SELECT COUNT(*) FROM offer_inventory i WHERE i.offer_id = o.id AND i.sold_order_id IS NULL)
			FROM offers o JOIN products p ON p.slug = o.product_slug
			WHERE o.seller_id = $1 ORDER BY o.id DESC`, user.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your listings"})
			return
		}
		defer rows.Close()
		listings := make([]sellerListing, 0)
		for rows.Next() {
			var listing sellerListing
			if err := rows.Scan(&listing.ID, &listing.Product, &listing.Platform, &listing.Region, &listing.Price, &listing.Currency, &listing.Delivery, &listing.Quantity); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your listings"})
				return
			}
			listings = append(listings, listing)
		}
		if err := rows.Err(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your listings"})
			return
		}
		writeJSON(w, http.StatusOK, listings)
	}
}

func createSellerListingHandler(db *sql.DB, keyCipher *keyCipher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := requireKeySeller(w, r, db)
		if !ok {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024*1024)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request sellerListingRequest
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid listing details"})
			return
		}
		request.ProductSlug = strings.TrimSpace(request.ProductSlug)
		request.Region = strings.TrimSpace(request.Region)
		keys := make([]string, 0)
		for _, key := range strings.Split(request.KeyCodes, "\n") {
			if key = strings.TrimSpace(key); key != "" {
				keys = append(keys, key)
			}
		}
		if request.ProductSlug == "" || len(request.ProductSlug) > 100 || request.Region == "" || len(request.Region) > 40 || strings.Contains(request.Region, "@") ||
			request.Price <= 0 || request.Price > 9_999_900 || len(keys) == 0 || len(keys) > 500 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter a product, region, valid price, and between 1 and 500 keys (one per line)"})
			return
		}
		for _, key := range keys {
			if len(key) > 2000 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "each key must be 2000 characters or fewer"})
				return
			}
		}
		encryptedKeys := make([]string, len(keys))
		for i, key := range keys {
			encrypted, err := keyCipher.encrypt(key)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not protect listing inventory"})
				return
			}
			encryptedKeys[i] = encrypted
		}
		var listing sellerListing
		var productSlug string
		err := db.QueryRowContext(r.Context(), `SELECT slug, name, platform FROM products WHERE slug = $1`, request.ProductSlug).
			Scan(&productSlug, &listing.Product, &listing.Platform)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose a product from the catalog"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify product"})
			return
		}
		offerID, err := demoKey()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create listing"})
			return
		}
		listing.ID = "seller-" + strings.ToLower(offerID)
		listing.Region = request.Region
		listing.Price = request.Price
		listing.Currency = "EUR"
		listing.Delivery = "Instant delivery"
		listing.Quantity = len(keys)
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save listing"})
			return
		}
		defer tx.Rollback()
		_, err = tx.ExecContext(r.Context(), `INSERT INTO offers
			(id, product_slug, seller, price, currency, region, delivery, seller_id)
			VALUES ($1, $2, (SELECT seller_display_name FROM users WHERE id=$3), $4, $5, $6, $7, $3)`, listing.ID, productSlug, user.ID,
			listing.Price, listing.Currency, listing.Region, listing.Delivery)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save listing"})
			return
		}
		for _, key := range encryptedKeys {
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO offer_inventory (offer_id, key_code, key_encrypted) VALUES ($1, $2, TRUE)`, listing.ID, key); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save listing inventory"})
				return
			}
		}
		if err := recordOfferPriceTx(r.Context(), tx, listing.ID, true); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not record listing price"})
			return
		}
		if err := recordProductSnapshotTx(r.Context(), tx, productSlug); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update product price history"})
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save listing"})
			return
		}
		writeJSON(w, http.StatusCreated, listing)
	}
}

func updateSellerListingHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := requireKeySeller(w, r, db)
		if !ok {
			return
		}
		var request struct {
			Price Money `json:"price"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || request.Price <= 0 || request.Price > 9_999_900 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter a valid price"})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update listing"})
			return
		}
		defer tx.Rollback()
		var productSlug string
		err = tx.QueryRowContext(r.Context(), `UPDATE offers SET price=$1 WHERE id=$2 AND seller_id=$3 RETURNING product_slug`, request.Price, r.PathValue("id"), user.ID).Scan(&productSlug)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "listing not found"})
			return
		}
		if err != nil || recordOfferPriceTx(r.Context(), tx, r.PathValue("id"), true) != nil || recordProductSnapshotTx(r.Context(), tx, productSlug) != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update listing price history"})
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update listing"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
	}
}

func deleteSellerListingHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := requireKeySeller(w, r, db)
		if !ok {
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not remove listing"})
			return
		}
		defer tx.Rollback()
		var productSlug string
		err = tx.QueryRowContext(r.Context(), `SELECT product_slug FROM offers WHERE id=$1 AND seller_id=$2 FOR UPDATE`, r.PathValue("id"), user.ID).Scan(&productSlug)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "listing not found"})
			return
		}
		if err != nil || recordOfferPriceTx(r.Context(), tx, r.PathValue("id"), false) != nil {
			writeJSON(w, 500, map[string]string{"error": "could not preserve listing price history"})
			return
		}
		if _, err = tx.ExecContext(r.Context(), `DELETE FROM offers WHERE id=$1 AND seller_id=$2`, r.PathValue("id"), user.ID); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not remove listing"})
			return
		}
		if err = recordProductSnapshotTx(r.Context(), tx, productSlug); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update product price history"})
			return
		}
		if err = tx.Commit(); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not remove listing"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
	}
}

func sellerSalesHandler(db *sql.DB) http.HandlerFunc {
	type sale struct {
		OrderID  string    `json:"orderId"`
		Product  string    `json:"product"`
		Platform string    `json:"platform"`
		Region   string    `json:"region"`
		Price    Money     `json:"price"`
		Currency string    `json:"currency"`
		SoldAt   time.Time `json:"soldAt"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := requireKeySeller(w, r, db)
		if !ok {
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT oi.order_id, oi.product_name, oi.platform, oi.region, oi.price, oi.currency, o.created_at
			FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE oi.seller_id = $1 AND o.order_status='completed' ORDER BY o.created_at DESC`, user.ID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your sales"})
			return
		}
		defer rows.Close()
		sales := make([]sale, 0)
		for rows.Next() {
			var item sale
			if err := rows.Scan(&item.OrderID, &item.Product, &item.Platform, &item.Region, &item.Price, &item.Currency, &item.SoldAt); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your sales"})
				return
			}
			sales = append(sales, item)
		}
		if rows.Err() != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load your sales"})
			return
		}
		writeJSON(w, http.StatusOK, sales)
	}
}

func requireKeySeller(w http.ResponseWriter, r *http.Request, db *sql.DB) (Account, bool) {
	user, err := userFromRequest(r.Context(), db, r)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to continue"})
		return Account{}, false
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify your account"})
		return Account{}, false
	}
	if user.Role != "key_seller" && user.Role != "admin" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "a seller account is required"})
		return Account{}, false
	}
	return user, true
}
