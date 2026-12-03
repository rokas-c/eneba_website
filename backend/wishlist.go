package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type wishlistEntry struct {
	ID                   int64            `json:"id"`
	Slug                 string           `json:"slug"`
	Name                 string           `json:"name"`
	Platform             string           `json:"platform"`
	Region               string           `json:"region"`
	Cover                string           `json:"cover"`
	ImageURL             string           `json:"imageUrl"`
	Price                float64          `json:"price"`
	Currency             string           `json:"currency"`
	Available            bool             `json:"available"`
	TargetPrice          *float64         `json:"targetPrice"`
	NotifyOnPriceDrop    bool             `json:"notifyOnPriceDrop"`
	NotifyOnAvailability bool             `json:"notifyOnAvailability"`
	AddedAt              time.Time        `json:"addedAt"`
	PreviousPrice        *float64         `json:"previousPrice"`
	LowestPrice          *float64         `json:"lowestPrice"`
	HighestPrice         *float64         `json:"highestPrice"`
	AveragePrice         *float64         `json:"averagePrice"`
	History              []map[string]any `json:"history"`
	Offers               []Offer          `json:"offers"`
}

func wishlistHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := accountForWishlist(w, r, db)
		if !ok {
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT wi.id,p.slug,p.name,p.platform,p.region,p.cover,p.image_url,
			COALESCE((SELECT MIN(o.price) FROM offers o WHERE o.product_slug=p.slug),p.price),
			COALESCE((SELECT o.currency FROM offers o WHERE o.product_slug=p.slug ORDER BY o.price LIMIT 1),p.currency),
			EXISTS(SELECT 1 FROM offers o WHERE o.product_slug=p.slug),wi.target_price,wi.notify_on_price_drop,wi.notify_on_availability,wi.added_at,
			(SELECT price FROM product_price_history h WHERE h.product_slug=p.slug ORDER BY recorded_at DESC,id DESC OFFSET 1 LIMIT 1),
			(SELECT MIN(price) FROM product_price_history h WHERE h.product_slug=p.slug),
			(SELECT MAX(price) FROM product_price_history h WHERE h.product_slug=p.slug),
			(SELECT AVG(price) FROM product_price_history h WHERE h.product_slug=p.slug),
			COALESCE((SELECT json_agg(json_build_object('price',h.price,'recordedAt',h.recorded_at) ORDER BY h.recorded_at)
				FROM (SELECT price,recorded_at FROM product_price_history WHERE product_slug=p.slug ORDER BY recorded_at DESC LIMIT 30) h),'[]'::json),
			COALESCE((SELECT json_agg(json_build_object('id',o.id,'seller',o.seller,'price',o.price,'currency',o.currency,'region',o.region,'delivery',o.delivery) ORDER BY o.price)
				FROM offers o WHERE o.product_slug=p.slug),'[]'::json)
			FROM wishlist_items wi JOIN products p ON p.slug=wi.product_slug WHERE wi.user_id=$1 ORDER BY wi.added_at DESC`, user.ID)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load wishlist"})
			return
		}
		defer rows.Close()
		result := make([]wishlistEntry, 0)
		for rows.Next() {
			var item wishlistEntry
			var previous, low, high, average sql.NullFloat64
			var historyJSON, offersJSON []byte
			if err := rows.Scan(&item.ID, &item.Slug, &item.Name, &item.Platform, &item.Region, &item.Cover, &item.ImageURL, &item.Price, &item.Currency, &item.Available, &item.TargetPrice, &item.NotifyOnPriceDrop, &item.NotifyOnAvailability, &item.AddedAt, &previous, &low, &high, &average, &historyJSON, &offersJSON); err != nil {
				writeJSON(w, 500, map[string]string{"error": "could not load wishlist"})
				return
			}
			if previous.Valid {
				item.PreviousPrice = &previous.Float64
			}
			if low.Valid {
				item.LowestPrice = &low.Float64
			}
			if high.Valid {
				item.HighestPrice = &high.Float64
			}
			if average.Valid {
				item.AveragePrice = &average.Float64
			}
			item.History = make([]map[string]any, 0)
			item.Offers = make([]Offer, 0)
			_ = json.Unmarshal(historyJSON, &item.History)
			_ = json.Unmarshal(offersJSON, &item.Offers)
			result = append(result, item)
		}
		if err := rows.Err(); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load wishlist"})
			return
		}
		writeJSON(w, 200, result)
	}
}

func addWishlistItemHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := accountForWishlist(w, r, db)
		if !ok {
			return
		}
		var body struct {
			ProductSlug string `json:"productSlug"`
		}
		if decodeWishlistJSON(w, r, &body, 2*1024) != nil {
			writeJSON(w, 400, map[string]string{"error": "choose a product"})
			return
		}
		body.ProductSlug = strings.TrimSpace(body.ProductSlug)
		if len(body.ProductSlug) < 1 || len(body.ProductSlug) > 100 {
			writeJSON(w, 400, map[string]string{"error": "invalid product"})
			return
		}
		result, err := db.ExecContext(r.Context(), `INSERT INTO wishlist_items(user_id,product_slug) SELECT $1,slug FROM products WHERE slug=$2 AND moderation_status='approved' ON CONFLICT(user_id,product_slug) DO NOTHING`, user.ID, body.ProductSlug)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not save wishlist item"})
			return
		}
		n, _ := result.RowsAffected()
		if n == 0 {
			var exists bool
			err = db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM wishlist_items wi JOIN products p ON p.slug=wi.product_slug WHERE wi.user_id=$1 AND wi.product_slug=$2)`, user.ID, body.ProductSlug).Scan(&exists)
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": "could not save wishlist item"})
				return
			}
			if exists {
				writeJSON(w, 409, map[string]string{"error": "already in your wishlist"})
				return
			}
			writeJSON(w, 404, map[string]string{"error": "product not found"})
			return
		}
		writeJSON(w, 201, map[string]string{"status": "added"})
	}
}

func updateWishlistItemHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := accountForWishlist(w, r, db)
		if !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		var body struct {
			TargetPrice          float64 `json:"targetPrice"`
			NotifyOnPriceDrop    bool    `json:"notifyOnPriceDrop"`
			NotifyOnAvailability bool    `json:"notifyOnAvailability"`
		}
		if err != nil || id < 1 || decodeWishlistJSON(w, r, &body, 2*1024) != nil || body.TargetPrice < 0 || body.TargetPrice > 99999 {
			writeJSON(w, 400, map[string]string{"error": "enter valid alert settings"})
			return
		}
		var target any
		if body.TargetPrice > 0 {
			target = body.TargetPrice
		}
		res, err := db.ExecContext(r.Context(), `UPDATE wishlist_items SET target_price=$1,notify_on_price_drop=$2,notify_on_availability=$3 WHERE id=$4 AND user_id=$5`, target, body.NotifyOnPriceDrop, body.NotifyOnAvailability, id, user.ID)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not save alert settings"})
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			writeJSON(w, 404, map[string]string{"error": "wishlist item not found"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "updated"})
	}
}

func deleteWishlistItemHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := accountForWishlist(w, r, db)
		if !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeJSON(w, 400, map[string]string{"error": "invalid wishlist item"})
			return
		}
		res, err := db.ExecContext(r.Context(), `DELETE FROM wishlist_items WHERE id=$1 AND user_id=$2`, id, user.ID)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not remove wishlist item"})
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			writeJSON(w, 404, map[string]string{"error": "wishlist item not found"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "removed"})
	}
}

func notificationsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := accountForWishlist(w, r, db)
		if !ok {
			return
		}
		var unread int
		if err := db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM notifications WHERE user_id=$1 AND is_read=FALSE`, user.ID).Scan(&unread); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load notifications"})
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT id,kind,title,message,product_slug,is_read,created_at FROM notifications WHERE user_id=$1 ORDER BY created_at DESC LIMIT 30`, user.ID)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load notifications"})
			return
		}
		defer rows.Close()
		items := make([]map[string]any, 0)
		for rows.Next() {
			var id int64
			var kind, title, message string
			var slug sql.NullString
			var read bool
			var created time.Time
			if rows.Scan(&id, &kind, &title, &message, &slug, &read, &created) != nil {
				continue
			}
			items = append(items, map[string]any{"id": id, "kind": kind, "title": title, "message": message, "productSlug": slug.String, "isRead": read, "createdAt": created})
		}
		writeJSON(w, 200, map[string]any{"unreadCount": unread, "items": items})
	}
}

func readNotificationHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := accountForWishlist(w, r, db)
		if !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeJSON(w, 400, map[string]string{"error": "invalid notification"})
			return
		}
		res, err := db.ExecContext(r.Context(), `UPDATE notifications SET is_read=TRUE WHERE id=$1 AND user_id=$2`, id, user.ID)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update notification"})
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			writeJSON(w, 404, map[string]string{"error": "notification not found"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "read"})
	}
}

func readAllNotificationsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := accountForWishlist(w, r, db)
		if !ok {
			return
		}
		if _, err := db.ExecContext(r.Context(), `UPDATE notifications SET is_read=TRUE WHERE user_id=$1 AND is_read=FALSE`, user.ID); err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update notifications"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "read"})
	}
}

func accountForWishlist(w http.ResponseWriter, r *http.Request, db *sql.DB) (Account, bool) {
	user, err := userFromRequest(r.Context(), db, r)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to continue"})
		return Account{}, false
	}
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "could not verify your account"})
		return Account{}, false
	}
	return user, true
}

func decodeWishlistJSON(w http.ResponseWriter, r *http.Request, target any, maxBytes int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("request must contain one JSON value")
	}
	return nil
}

func recordProductPrices(ctx context.Context, db *sql.DB) error {
	offerRows, err := db.QueryContext(ctx, `SELECT id FROM offers`)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for offerRows.Next() {
		var id string
		if err := offerRows.Scan(&id); err != nil {
			offerRows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := offerRows.Err(); err != nil {
		offerRows.Close()
		return err
	}
	offerRows.Close()
	for _, id := range ids {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := recordOfferPriceTx(ctx, tx, id, true); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT slug FROM products WHERE moderation_status='approved'`)
	if err != nil {
		return err
	}
	slugs := make([]string, 0)
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			rows.Close()
			return err
		}
		slugs = append(slugs, slug)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, slug := range slugs {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := recordProductSnapshotTx(ctx, tx, slug); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
