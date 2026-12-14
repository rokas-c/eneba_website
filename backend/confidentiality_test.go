package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPopularSearchesExcludePrivateInput(t *testing.T) {
	db := accountingTestDB(t)
	resetSearchRateBuckets(t)
	const canary = "unpublishedmarker"
	if _, err := db.Exec(`INSERT INTO products(slug,name,category,platform,region,price,currency,cover,description) VALUES('search-game','Search Game','Adventure','PC','Global',1,'EUR','blue','test')`); err != nil {
		t.Fatal("product setup failed")
	}
	for _, term := range []string{canary, "search"} {
		w := httptest.NewRecorder()
		productSearchHandler(db, true)(w, httptest.NewRequest("GET", "/api/search?q="+term, nil))
		if w.Code != 200 {
			t.Fatal("search failed")
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM search_queries WHERE query<> 'search game'").Scan(&count); err != nil || count != 0 {
		t.Fatal("stored raw input")
	}
	if _, err := db.Exec("INSERT INTO search_queries(query,search_count) VALUES($1,99)", canary); err != nil {
		t.Fatal("legacy setup failed")
	}
	w := httptest.NewRecorder()
	searchSuggestionsHandler(db)(w, httptest.NewRequest("GET", "/api/search/suggestions", nil))
	if w.Code != 200 || strings.Contains(w.Body.String(), canary) || !strings.Contains(w.Body.String(), `"popular":["search game"]`) {
		t.Fatal("unexpected public terms")
	}
}

func TestSensitiveErrorsStayPrivate(t *testing.T) {
	db := accountingTestDB(t)
	const marker = "synthetic-private-diagnostic"
	var job backgroundJob
	if err := db.QueryRow(`INSERT INTO background_jobs(job_type,status,idempotency_key) VALUES('test','running','test') RETURNING id`).Scan(&job.ID); err != nil {
		t.Fatal("job setup failed")
	}
	job.Attempt, job.MaxAttempts = 1, 1
	if err := finishBackgroundJob(context.Background(), db, job, errors.New(marker), 0); err != nil {
		t.Fatal("job processing failed")
	}
	var last, message string
	if err := db.QueryRow("SELECT last_error,message FROM background_jobs j JOIN job_execution_logs l ON l.job_id=j.id WHERE j.id=$1", job.ID).Scan(&last, &message); err != nil || last != "Job failed." || message != "Job failed." {
		t.Fatal("unexpected persisted diagnostic")
	}
	if _, err := db.Exec("ALTER TABLE products RENAME TO private_test_catalog"); err != nil {
		t.Fatal("error setup failed")
	}
	w := httptest.NewRecorder()
	productSearchHandler(db, false)(w, httptest.NewRequest("GET", "/api/products", nil))
	if w.Code != 500 || strings.TrimSpace(w.Body.String()) != `{"error":"could not load products"}` || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unexpected database error response")
	}
}
