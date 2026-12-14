package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
)

func pricePeriod(r *http.Request) (string, string, bool) {
	period := r.URL.Query().Get("period")
	switch period {
	case "", "all":
		return "all", "", true
	case "7d":
		return period, "7 days", true
	case "30d":
		return period, "30 days", true
	case "90d":
		return period, "90 days", true
	case "180d":
		return period, "180 days", true
	default:
		return "", "", false
	}
}

type marketPricePoint struct {
	Price      *Money    `json:"price"`
	Lowest     *Money    `json:"lowestPrice"`
	Average    *Money    `json:"averagePrice"`
	Highest    *Money    `json:"highestPrice"`
	Available  bool      `json:"available"`
	Currency   string    `json:"currency"`
	RecordedAt time.Time `json:"recordedAt"`
}

func priceHistoryHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, interval, ok := pricePeriod(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "period must be 7d, 30d, 90d, 180d, or all"})
			return
		}
		slug := r.PathValue("slug")
		query := `SELECT price,lowest_price,average_price,highest_price,available,COALESCE(currency,''),recorded_at FROM product_price_history WHERE product_slug=$1`
		args := []any{slug}
		if interval != "" {
			query += ` AND recorded_at >= NOW()-$2::interval`
			args = append(args, interval)
		}
		query += ` ORDER BY recorded_at,id LIMIT 1000`
		rows, err := db.QueryContext(r.Context(), query, args...)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load price history"})
			return
		}
		defer rows.Close()
		points := make([]marketPricePoint, 0)
		for rows.Next() {
			var p marketPricePoint
			var price, low, avg, high sql.Null[Money]
			if err := rows.Scan(&price, &low, &avg, &high, &p.Available, &p.Currency, &p.RecordedAt); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read price history"})
				return
			}
			p.Price, p.Lowest, p.Average, p.Highest = nullMoney(price), nullMoney(low), nullMoney(avg), nullMoney(high)
			points = append(points, p)
		}
		if rows.Err() != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read price history"})
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=30")
		writeJSON(w, http.StatusOK, points)
	}
}

func nullMoney(value sql.Null[Money]) *Money {
	if !value.Valid {
		return nil
	}
	return &value.V
}

func productPriceStatisticsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		period, interval, ok := pricePeriod(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "period must be 7d, 30d, 90d, 180d, or all"})
			return
		}
		slug := r.PathValue("slug")
		var exists bool
		if err := db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM products WHERE slug=$1 AND moderation_status='approved')`, slug).Scan(&exists); err != nil || !exists {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "product not found"})
			return
		}
		var currentLow, currentHigh, currentAverage, historicalLow, historicalHigh, historicalAverage, first, last sql.Null[Money]
		var count int64
		query := `WITH period_rows AS (SELECT id,lowest_price,average_price,highest_price,recorded_at FROM product_price_history WHERE product_slug=$1 AND available=TRUE AND lowest_price IS NOT NULL AND ($2='' OR recorded_at >= NOW()-NULLIF($2,'')::interval)), current_offers AS (SELECT price FROM offers o WHERE o.product_slug=$1 AND (o.seller_id IS NULL OR EXISTS(SELECT 1 FROM offer_inventory i WHERE i.offer_id=o.id AND i.sold_order_id IS NULL))) SELECT (SELECT MIN(price) FROM current_offers),(SELECT MAX(price) FROM current_offers),(SELECT ROUND(AVG(price),2) FROM current_offers),MIN(lowest_price),MAX(highest_price),ROUND(AVG(average_price),2),(SELECT lowest_price FROM period_rows ORDER BY recorded_at,id LIMIT 1),(SELECT lowest_price FROM period_rows ORDER BY recorded_at DESC LIMIT 1),COUNT(*) FROM period_rows`
		if err := db.QueryRowContext(r.Context(), query, slug, interval).Scan(&currentLow, &currentHigh, &currentAverage, &historicalLow, &historicalHigh, &historicalAverage, &first, &last, &count); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not calculate price statistics"})
			return
		}
		var previous sql.Null[Money]
		_ = db.QueryRowContext(r.Context(), `SELECT lowest_price FROM product_price_history WHERE product_slug=$1 AND available=TRUE AND lowest_price IS NOT NULL ORDER BY recorded_at DESC,id DESC OFFSET 1 LIMIT 1`, slug).Scan(&previous)
		var change *json.Number
		if count >= 2 && first.Valid && last.Valid && first.V != 0 {
			v := priceChange(last.V, first.V)
			change = &v
		}
		w.Header().Set("Cache-Control", "public, max-age=30")
		writeJSON(w, http.StatusOK, map[string]any{
			"period": period, "observations": count,
			"currentLowest": nullMoney(currentLow), "currentHighest": nullMoney(currentHigh), "currentAverage": nullMoney(currentAverage),
			"historicalLowest": nullMoney(historicalLow), "historicalHighest": nullMoney(historicalHigh), "averageRecordedPrice": nullMoney(historicalAverage),
			"previousRecordedPrice": nullMoney(previous), "percentageChange": change,
		})
	}
}

func productPriceInsightsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		period, interval, ok := pricePeriod(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "period must be 7d, 30d, 90d, 180d, or all"})
			return
		}
		slug := r.PathValue("slug")
		var current, low, average, first, last sql.Null[Money]
		var count int
		err := db.QueryRowContext(r.Context(), `WITH h AS (SELECT lowest_price,average_price,recorded_at FROM product_price_history WHERE product_slug=$1 AND available AND lowest_price IS NOT NULL AND ($2='' OR recorded_at >= NOW()-NULLIF($2,'')::interval)) SELECT (SELECT MIN(price) FROM offers o WHERE o.product_slug=$1 AND (o.seller_id IS NULL OR EXISTS(SELECT 1 FROM offer_inventory i WHERE i.offer_id=o.id AND i.sold_order_id IS NULL))),MIN(lowest_price),ROUND(AVG(average_price),2),(SELECT lowest_price FROM h ORDER BY recorded_at LIMIT 1),(SELECT lowest_price FROM h ORDER BY recorded_at DESC LIMIT 1),COUNT(*) FROM h`, slug, interval).Scan(&current, &low, &average, &first, &last, &count)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not calculate price insights"})
			return
		}
		insights := make([]string, 0, 3)
		if current.Valid && low.Valid && count >= 2 && current.V <= low.V {
			insights = append(insights, "Currently at its lowest recorded price.")
		}
		if current.Valid && average.Valid && count >= 2 && average.V > 0 {
			delta := (average.V - current.V) * 100
			if delta >= average.V {
				insights = append(insights, "Currently "+strconv.FormatInt(int64((delta+average.V/2)/average.V), 10)+"% below its "+period+" average.")
			} else if delta <= -average.V {
				insights = append(insights, "Currently above its "+period+" average.")
			}
		}
		if count >= 2 && first.Valid && last.Valid && first.V != 0 {
			delta := (last.V - first.V) * 100
			if delta > -first.V && delta < first.V {
				insights = append(insights, "Price has stayed stable over the selected period.")
			} else if delta > 0 {
				insights = append(insights, "Price increased over the selected period.")
			} else {
				insights = append(insights, "Price decreased over the selected period.")
			}
		}
		w.Header().Set("Cache-Control", "public, max-age=30")
		writeJSON(w, http.StatusOK, map[string]any{"period": period, "observations": count, "insights": insights})
	}
}

func productOffersHandler(db *sql.DB) http.HandlerFunc {
	type offer struct {
		ID                 string           `json:"id"`
		Seller             publicSellerName `json:"seller"`
		Price              Money            `json:"price"`
		Currency           string           `json:"currency"`
		Region             string           `json:"region"`
		Delivery           string           `json:"delivery"`
		PreviousPrice      *Money           `json:"previousPrice"`
		PriceChangePercent *json.Number     `json:"priceChangePercent"`
		Available          bool             `json:"available"`
		SellerRating       *float64         `json:"sellerRating"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.QueryContext(r.Context(), `SELECT o.id,o.seller,o.price,o.currency,o.region,o.delivery,
			(SELECT price FROM seller_offer_price_history h WHERE h.offer_id=o.id ORDER BY recorded_at DESC,id DESC OFFSET 1 LIMIT 1),
			(o.seller_id IS NULL OR EXISTS(SELECT 1 FROM offer_inventory i WHERE i.offer_id=o.id AND i.sold_order_id IS NULL))
			FROM public_offers o JOIN products p ON p.slug=o.product_slug
            WHERE o.product_slug=$1 AND p.moderation_status='approved' ORDER BY o.price,o.id`, r.PathValue("slug"))
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load offers"})
			return
		}
		defer rows.Close()
		result := make([]offer, 0)
		for rows.Next() {
			var item offer
			var previous sql.Null[Money]
			if err := rows.Scan(&item.ID, &item.Seller, &item.Price, &item.Currency, &item.Region, &item.Delivery, &previous, &item.Available); err != nil {
				writeJSON(w, 500, map[string]string{"error": "could not read offers"})
				return
			}
			item.PreviousPrice = nullMoney(previous)
			if item.PreviousPrice != nil && *item.PreviousPrice != 0 {
				v := priceChange(item.Price, *item.PreviousPrice)
				item.PriceChangePercent = &v
			}
			result = append(result, item)
		}
		if rows.Err() != nil {
			writeJSON(w, 500, map[string]string{"error": "could not read offers"})
			return
		}
		writeJSON(w, 200, result)
	}
}

func offerPriceHistoryHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, interval, ok := pricePeriod(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "period must be 7d, 30d, 90d, 180d, or all"})
			return
		}
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 500 {
				writeJSON(w, 400, map[string]string{"error": "limit must be between 1 and 500"})
				return
			}
			limit = n
		}
		offset := 0
		if raw := r.URL.Query().Get("offset"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > 100000 {
				writeJSON(w, 400, map[string]string{"error": "invalid offset"})
				return
			}
			offset = n
		}
		rows, err := db.QueryContext(r.Context(), `SELECT price,currency,available,recorded_at FROM seller_offer_price_history WHERE offer_id=$1 AND ($2='' OR recorded_at >= NOW()-NULLIF($2,'')::interval) ORDER BY recorded_at DESC,id DESC LIMIT $3 OFFSET $4`, r.PathValue("id"), interval, limit, offset)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not load offer price history"})
			return
		}
		defer rows.Close()
		type point struct {
			Price      Money     `json:"price"`
			Currency   string    `json:"currency"`
			Available  bool      `json:"available"`
			RecordedAt time.Time `json:"recordedAt"`
		}
		points := make([]point, 0)
		for rows.Next() {
			var p point
			if err := rows.Scan(&p.Price, &p.Currency, &p.Available, &p.RecordedAt); err != nil {
				writeJSON(w, 500, map[string]string{"error": "could not read offer price history"})
				return
			}
			points = append(points, p)
		}
		if rows.Err() != nil {
			writeJSON(w, 500, map[string]string{"error": "could not read offer price history"})
			return
		}
		writeJSON(w, 200, points)
	}
}

func recordOfferPriceTx(ctx context.Context, tx *sql.Tx, id string, available bool) error {
	var productSlug, seller, currency string
	var sellerID sql.NullInt64
	var price string
	err := tx.QueryRowContext(ctx, `SELECT product_slug,seller,seller_id,price::text,currency FROM public_offers WHERE id=$1 FOR UPDATE`, id).Scan(&productSlug, &seller, &sellerID, &price, &currency)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var lastPrice, lastCurrency string
	var lastAvailable bool
	err = tx.QueryRowContext(ctx, `SELECT price::text,currency,available FROM seller_offer_price_history WHERE offer_id=$1 ORDER BY recorded_at DESC,id DESC LIMIT 1`, id).Scan(&lastPrice, &lastCurrency, &lastAvailable)
	if err == nil && lastPrice == price && lastCurrency == currency && lastAvailable == available {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO seller_offer_price_history(offer_id,product_slug,seller_id,seller_name,price,currency,available) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, productSlug, sellerID, seller, price, currency, available)
	return err
}

func recordProductSnapshotTx(ctx context.Context, tx *sql.Tx, slug string) error {
	var lockedSlug string
	if err := tx.QueryRowContext(ctx, `SELECT slug FROM products WHERE slug=$1 FOR UPDATE`, slug).Scan(&lockedSlug); err != nil {
		return err
	}
	var basePrice string
	var baseCurrency string
	if err := tx.QueryRowContext(ctx, `SELECT price::text,currency FROM products WHERE slug=$1`, slug).Scan(&basePrice, &baseCurrency); err != nil {
		return err
	}
	var low, avg, high sql.NullString
	var currency sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT MIN(o.price)::text,ROUND(AVG(o.price),2)::text,MAX(o.price)::text,(array_agg(o.currency ORDER BY o.price))[1]
		FROM offers o WHERE o.product_slug=$1 AND (o.seller_id IS NULL OR EXISTS(SELECT 1 FROM offer_inventory i WHERE i.offer_id=o.id AND i.sold_order_id IS NULL))`, slug).Scan(&low, &avg, &high, &currency)
	if err != nil {
		return err
	}
	available := low.Valid
	legacyPrice := basePrice
	if low.Valid {
		legacyPrice = low.String
	}
	cur := baseCurrency
	if currency.Valid {
		cur = currency.String
	}
	var lastLow, lastAvg, lastHigh sql.NullString
	var lastAvailable bool
	err = tx.QueryRowContext(ctx, `SELECT lowest_price::text,average_price::text,highest_price::text,available FROM product_price_history WHERE product_slug=$1 ORDER BY recorded_at DESC,id DESC LIMIT 1`, slug).Scan(&lastLow, &lastAvg, &lastHigh, &lastAvailable)
	if err == nil && lastLow.String == low.String && lastAvg.String == avg.String && lastHigh.String == high.String && lastAvailable == available {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	previousExists := err == nil
	var historyID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO product_price_history(product_slug,price,available,lowest_price,average_price,highest_price,currency) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`, slug, legacyPrice, available, nullString(low), nullString(avg), nullString(high), cur).Scan(&historyID)
	if err != nil {
		return err
	}
	if previousExists && available && lastAvailable && lastLow.Valid && low.Valid && low.String != "" {
		oldLow, parseErr := parseMoney(lastLow.String)
		if parseErr != nil {
			return parseErr
		}
		newLow, parseErr := parseMoney(low.String)
		if parseErr != nil {
			return parseErr
		}
		if newLow < oldLow {
			message := "Price dropped to " + low.String + " " + cur
			if _, err = tx.ExecContext(ctx, `INSERT INTO notifications(user_id,kind,title,message,product_slug,event_key) SELECT user_id,'price_drop','Price drop',$1,$2,CAST(user_id AS TEXT)||':'||CAST($3 AS TEXT)||':drop' FROM wishlist_items WHERE product_slug=$2 AND notify_on_price_drop ON CONFLICT(event_key) DO NOTHING`, message, slug, historyID); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO notifications(user_id,kind,title,message,product_slug,event_key) SELECT user_id,'target_price','Target price reached',$1,$2,CAST(user_id AS TEXT)||':'||CAST($3 AS TEXT)||':target' FROM wishlist_items WHERE product_slug=$2 AND target_price IS NOT NULL AND $4::numeric<=target_price ON CONFLICT(event_key) DO NOTHING`, message, slug, historyID, low.String); err != nil {
				return err
			}
		}
	}
	if previousExists && !lastAvailable && available {
		if _, err = tx.ExecContext(ctx, `INSERT INTO notifications(user_id,kind,title,message,product_slug,event_key) SELECT user_id,'available','Back in stock',$1,$2,CAST(user_id AS TEXT)||':'||CAST($3 AS TEXT)||':available' FROM wishlist_items WHERE product_slug=$2 AND notify_on_availability ON CONFLICT(event_key) DO NOTHING`, slug+" is available again", slug, historyID); err != nil {
			return err
		}
	}
	return nil
}

func nullString(v sql.NullString) any {
	if !v.Valid {
		return nil
	}
	return v.String
}
