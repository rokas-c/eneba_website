package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const searchPageSize = 24

var searchCleanup struct {
	sync.Mutex
	last time.Time
}

func productSearchHandler(db *sql.DB, isSearch bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isSearch && !allowSearchRequest(r) {
			w.Header().Set("Retry-After", "60")
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many search requests; try again shortly"})
			return
		}
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(query) > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "search query is too long"})
			return
		}
		if isSearch && query == "" {
			w.Header().Set("X-Total-Count", "0")
			writeJSON(w, http.StatusOK, []Product{})
			return
		}
		options, err := productListOptions(r, isSearch)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		products, total, err := queryProducts(r.Context(), db, query, options)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load products"})
			return
		}
		// Count an approved result, never persist or publish the submitted search text.
		if isSearch && options.Offset == 0 && len(products) > 0 {
			recordSearchQuery(r.Context(), db, products[0].Name)
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		writeJSON(w, http.StatusOK, products)
	}
}

type productQueryOptions struct {
	Category, Platform, Region, Sort string
	Limit, Offset                    int
}

func productListOptions(r *http.Request, search bool) (productQueryOptions, error) {
	query := r.URL.Query()
	options := productQueryOptions{Category: strings.TrimSpace(query.Get("category")), Platform: strings.TrimSpace(query.Get("platform")), Region: strings.TrimSpace(query.Get("region")), Sort: query.Get("sort"), Limit: 100}
	if len(options.Category) > 100 || len(options.Platform) > 100 || len(options.Region) > 100 {
		return options, fmt.Errorf("filter value is too long")
	}
	if search {
		options.Limit = searchPageSize
	}
	if options.Sort == "" {
		options.Sort = "recommended"
	}
	if options.Sort != "recommended" && options.Sort != "price-low" && options.Sort != "price-high" && options.Sort != "name" {
		return options, fmt.Errorf("invalid sort order")
	}
	for key, destination := range map[string]*int{"limit": &options.Limit, "offset": &options.Offset} {
		if raw := query.Get(key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || (key == "limit" && (n == 0 || n > 100)) || (key == "offset" && n > 100000) {
				return options, fmt.Errorf("invalid %s", key)
			}
			*destination = n
		}
	}
	return options, nil
}

func queryProducts(ctx context.Context, db *sql.DB, search string, options productQueryOptions) ([]Product, int, error) {
	args := make([]any, 0, 7)
	conditions := []string{"p.moderation_status = 'approved'"}
	add := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}
	if search != "" {
		for _, term := range strings.Fields(strings.ToLower(search)) {
			q := add(term)
			pattern := add(term)
			conditions = append(conditions, `(lower(p.name || ' ' || p.category || ' ' || p.platform) LIKE '%'||`+pattern+`||'%' OR EXISTS (SELECT 1 FROM unnest(ARRAY[lower(p.name),lower(p.category),lower(p.platform)]) AS field CROSS JOIN LATERAL regexp_split_to_table(field, '\s+') AS word WHERE word LIKE '%'||`+q+`||'%' OR (length(`+q+`) >= 4 AND similarity(word,`+q+`) >= 0.4)))`)
		}
	}
	if options.Category != "" && options.Category != "all" {
		switch options.Category {
		case "games":
			// The current Games section intentionally includes every approved product.
		case "software":
			conditions = append(conditions, `p.category ILIKE '%software%'`)
		case "gift-cards":
			conditions = append(conditions, `p.category ~* 'gift.?card|ecard'`)
		case "top-ups":
			conditions = append(conditions, `p.category ~* 'top.?up|e-money'`)
		case "giveaway":
			conditions = append(conditions, `FALSE`)
		default:
			conditions = append(conditions, "p.category = "+add(options.Category))
		}
	}
	for _, filter := range []struct{ column, value string }{{"p.platform", options.Platform}, {"p.region", options.Region}} {
		if filter.value != "" && filter.value != "all" {
			conditions = append(conditions, filter.column+" = "+add(filter.value))
		}
	}
	where := strings.Join(conditions, " AND ")
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products p WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := map[string]string{"recommended": "f.name, f.slug", "price-low": "f.effective_price ASC, f.name, f.slug", "price-high": "f.effective_price DESC, f.name, f.slug", "name": "f.name, f.slug"}[options.Sort]
	limitArg, offsetArg := add(options.Limit), add(options.Offset)
	rows, err := db.QueryContext(ctx, `WITH filtered AS (
		SELECT p.slug,p.name,p.category,p.platform,p.region,p.price,p.currency,p.cover,p.description,p.image_url,
			COALESCE(best_offer.price,p.price) AS effective_price,
			COALESCE(best_offer.currency,p.currency) AS effective_currency
		FROM products p LEFT JOIN LATERAL (SELECT price,currency FROM offers WHERE product_slug=p.slug ORDER BY price,id LIMIT 1) best_offer ON TRUE
		WHERE `+where+`
	)
	SELECT f.slug,f.name,f.category,f.platform,f.region,f.effective_price,f.effective_currency,f.cover,f.description,f.image_url,
		COALESCE((SELECT json_agg(json_build_object('id',o.id,'seller',o.seller,'price',o.price,'currency',o.currency,'region',o.region,'delivery',o.delivery) ORDER BY o.price,o.id) FROM public_offers o WHERE o.product_slug=f.slug),'[]'::json)
	FROM filtered f ORDER BY `+order+` LIMIT `+limitArg+` OFFSET `+offsetArg, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	products := make([]Product, 0)
	for rows.Next() {
		var product Product
		var offers []byte
		if err := rows.Scan(&product.Slug, &product.Name, &product.Category, &product.Platform, &product.Region, &product.Price, &product.Currency, &product.Cover, &product.Description, &product.ImageURL, &offers); err != nil {
			return nil, 0, err
		}
		if err := json.Unmarshal(offers, &product.Offers); err != nil {
			return nil, 0, err
		}
		products = append(products, product)
	}
	return products, total, rows.Err()
}

type searchRateBucket struct {
	started time.Time
	count   int
}

var searchRates = struct {
	sync.Mutex
	buckets map[string]searchRateBucket
}{buckets: make(map[string]searchRateBucket)}

func allowSearchRequest(r *http.Request) bool {
	// shortcut: limits are process-local for the single-instance demo; use shared storage before scaling out.
	clientIP := authClientIP(r, trustRenderProxy)
	now := time.Now()
	searchRates.Lock()
	defer searchRates.Unlock()
	if len(searchRates.buckets) > 10000 {
		for key, bucket := range searchRates.buckets {
			if now.Sub(bucket.started) >= time.Minute {
				delete(searchRates.buckets, key)
			}
		}
	}
	bucket := searchRates.buckets[clientIP]
	if bucket.started.IsZero() && len(searchRates.buckets) >= 10000 {
		return false
	}
	if now.Sub(bucket.started) >= time.Minute || bucket.started.IsZero() {
		bucket = searchRateBucket{started: now}
	}
	if bucket.count >= 60 {
		searchRates.buckets[clientIP] = bucket
		return false
	}
	bucket.count++
	searchRates.buckets[clientIP] = bucket
	return true
}

func recordSearchQuery(ctx context.Context, db *sql.DB, query string) {
	query = strings.ToLower(strings.Join(strings.Fields(query), " "))
	if len(query) < 2 || len(query) > 100 || strings.Contains(query, "@") {
		return
	}
	_, _ = db.ExecContext(ctx, `INSERT INTO search_queries (query, search_count) VALUES ($1, 1)
		ON CONFLICT (query) DO UPDATE SET search_count = search_queries.search_count + 1, updated_at = NOW()`, query)
	searchCleanup.Lock()
	if time.Since(searchCleanup.last) > time.Hour {
		searchCleanup.last = time.Now()
		searchCleanup.Unlock()
		_, _ = db.ExecContext(ctx, `DELETE FROM search_queries WHERE updated_at < NOW() - INTERVAL '90 days' OR query IN (SELECT query FROM search_queries ORDER BY search_count DESC, updated_at DESC OFFSET 1000)`)
		return
	}
	searchCleanup.Unlock()
}

func searchSuggestionsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(query) > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "search query is too long"})
			return
		}
		if !allowSearchRequest(r) {
			w.Header().Set("Retry-After", "60")
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many search requests; try again shortly"})
			return
		}
		category := strings.TrimSpace(r.URL.Query().Get("category"))
		platform := strings.TrimSpace(r.URL.Query().Get("platform"))
		region := strings.TrimSpace(r.URL.Query().Get("region"))
		matches, _, err := queryProducts(r.Context(), db, query, productQueryOptions{Category: category, Platform: platform, Region: region, Sort: "recommended", Limit: 5})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load search suggestions"})
			return
		}
		popular := make([]string, 0, 5)
		rows, err := db.QueryContext(r.Context(), `SELECT query FROM search_queries WHERE query NOT LIKE '%@%'
            AND EXISTS (SELECT 1 FROM products p WHERE p.moderation_status='approved' AND lower(p.name)=search_queries.query)
            AND ($1='' OR query ILIKE '%'||$1||'%') ORDER BY search_count DESC, updated_at DESC LIMIT 5`, query)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load popular searches"})
			return
		}
		defer rows.Close()
		for rows.Next() {
			var term string
			if err := rows.Scan(&term); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load popular searches"})
				return
			}
			popular = append(popular, term)
		}
		if rows.Err() != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load popular searches"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"products": matches, "popular": popular})
	}
}
