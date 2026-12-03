package main

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
)

func recordSearchQuery(ctx context.Context, db *sql.DB, query string) {
	query = strings.ToLower(strings.Join(strings.Fields(query), " "))
	if len(query) < 2 || len(query) > 100 {
		return
	}
	_, _ = db.ExecContext(ctx, `INSERT INTO search_queries (query, search_count) VALUES ($1, 1)
		ON CONFLICT (query) DO UPDATE SET search_count = search_queries.search_count + 1, updated_at = NOW()`, query)
}

func searchSuggestionsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(query) > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "search query is too long"})
			return
		}
		products, err := loadProducts(r.Context(), db)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load search suggestions"})
			return
		}
		matches := searchProducts(products, query)
		if query == "" {
			matches = products
		}
		if len(matches) > 5 {
			matches = matches[:5]
		}
		popular := make([]string, 0, 5)
		rows, err := db.QueryContext(r.Context(), `SELECT query FROM search_queries ORDER BY search_count DESC, updated_at DESC LIMIT 20`)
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
			if query == "" || strings.Contains(strings.ToLower(term), strings.ToLower(query)) {
				popular = append(popular, term)
				if len(popular) == 5 {
					break
				}
			}
		}
		if rows.Err() != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load popular searches"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"products": matches, "popular": popular})
	}
}
