package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDatabaseSearchFiltersSortsAndPaginates(t *testing.T) {
	db := accountingTestDB(t)
	for _, product := range []struct {
		slug, name, platform, region string
		price                        Money
	}{
		{"aether-echoes", "Aether Echoes", "PC", "EU", 1800},
		{"aether-arena", "Aether Arena", "PC", "EU", 1200},
		{"aether-north", "Aether North", "PC", "NA", 300},
		{"other-game", "Other Game", "PC", "EU", 100},
	} {
		if _, err := db.Exec(`INSERT INTO products(slug,name,category,platform,region,price,currency,cover,description) VALUES($1,$2,'Adventure',$3,$4,$5,'EUR','blue','test')`, product.slug, product.name, product.platform, product.region, product.price); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO offers(id,product_slug,seller,price,currency,region,delivery) VALUES('echo-low','aether-echoes','seller',5,'EUR','EU','instant'),('echo-high','aether-echoes','seller2',8,'EUR','EU','instant')`); err != nil {
		t.Fatal(err)
	}

	options := productQueryOptions{Platform: "PC", Region: "EU", Sort: "price-low", Limit: 1}
	pageOne, total, err := queryProducts(context.Background(), db, "aether", options)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(pageOne) != 1 || pageOne[0].Slug != "aether-echoes" || pageOne[0].Price != 500 || len(pageOne[0].Offers) != 2 {
		t.Fatalf("filtered first page = %#v total=%d", pageOne, total)
	}
	options.Offset = 1
	pageTwo, secondTotal, err := queryProducts(context.Background(), db, "aether", options)
	if err != nil {
		t.Fatal(err)
	}
	if secondTotal != total || len(pageTwo) != 1 || pageTwo[0].Slug != "aether-arena" {
		t.Fatalf("filtered second page = %#v total=%d", pageTwo, secondTotal)
	}
	typos, typoTotal, err := queryProducts(context.Background(), db, "aethr", productQueryOptions{Sort: "name", Limit: 24})
	if err != nil {
		t.Fatal(err)
	}
	if typoTotal != 3 || len(typos) != 3 {
		t.Fatalf("typo tolerant search returned %#v total=%d", typos, typoTotal)
	}
}

func TestSearchEndpointPaginatesAndRateLimits(t *testing.T) {
	db := accountingTestDB(t)
	if _, err := db.Exec(`INSERT INTO products(slug,name,category,platform,region,price,currency,cover,description) VALUES('search-one','Search One','Adventure','PC','Global',1,'EUR','blue','test'),('search-two','Search Two','Adventure','PC','Global',2,'EUR','blue','test')`); err != nil {
		t.Fatal(err)
	}
	handler := productSearchHandler(db, true)
	request := httptest.NewRequest(http.MethodGet, "/api/search?q=search&limit=1", nil)
	request.RemoteAddr = "198.51.100.91:1234"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var products []Product
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &products) != nil || len(products) != 1 || response.Header().Get("X-Total-Count") != "2" {
		t.Fatalf("first search page: status=%d header=%q body=%s", response.Code, response.Header().Get("X-Total-Count"), response.Body.String())
	}
	blocked := false
	for range 60 {
		r := httptest.NewRequest(http.MethodGet, "/api/search?q=search", nil)
		r.RemoteAddr = "198.51.100.92:1234"
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d unexpectedly returned %d", len(strings.Fields(w.Body.String())), w.Code)
		}
	}
	last := httptest.NewRequest(http.MethodGet, "/api/search?q=search", nil)
	last.RemoteAddr = "198.51.100.92:1234"
	lastResponse := httptest.NewRecorder()
	handler.ServeHTTP(lastResponse, last)
	blocked = lastResponse.Code == http.StatusTooManyRequests && lastResponse.Header().Get("Retry-After") == "60"
	if !blocked {
		t.Fatalf("rate limiter allowed the 61st request: status=%d", lastResponse.Code)
	}
	badOffset := httptest.NewRequest(http.MethodGet, "/api/search?q=search&offset=-1", nil)
	badOffset.RemoteAddr = "198.51.100.93:1234"
	badResponse := httptest.NewRecorder()
	handler.ServeHTTP(badResponse, badOffset)
	if badResponse.Code != http.StatusBadRequest {
		t.Fatalf("negative offset returned %d", badResponse.Code)
	}
}

func resetSearchRateBuckets(t *testing.T) {
	t.Helper()
	searchRates.Lock()
	previous := searchRates.buckets
	searchRates.buckets = make(map[string]searchRateBucket)
	searchRates.Unlock()
	t.Cleanup(func() {
		searchRates.Lock()
		searchRates.buckets = previous
		searchRates.Unlock()
	})
}

func TestSearchRateLimiterUsesTrustedClientIP(t *testing.T) {
	previousTrust := trustRenderProxy
	t.Cleanup(func() { trustRenderProxy = previousTrust })
	resetSearchRateBuckets(t)

	request := func(remote, clientIP string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/search?q=test", nil)
		r.RemoteAddr = remote
		r.Header.Set("CF-Connecting-IP", clientIP)
		r.Header.Set("X-Forwarded-For", clientIP)
		return r
	}

	trustRenderProxy = false
	for i := 0; i < 60; i++ {
		if !allowSearchRequest(request("10.0.0.8:8080", "198.51.100.1")) {
			t.Fatalf("direct client was unexpectedly blocked at request %d", i+1)
		}
	}
	if allowSearchRequest(request("10.0.0.8:8080", "198.51.100.2")) {
		t.Fatal("untrusted forwarded headers bypassed the direct connection limit")
	}
	if !allowSearchRequest(request("10.0.0.9:8080", "198.51.100.1")) {
		t.Fatal("a different direct client IP should have an independent limit")
	}

	resetSearchRateBuckets(t)
	trustRenderProxy = true
	for i := 0; i < 60; i++ {
		if !allowSearchRequest(request("10.0.0.8:8080", "198.51.100.1")) {
			t.Fatalf("trusted proxy client was unexpectedly blocked at request %d", i+1)
		}
	}
	if allowSearchRequest(request("10.0.0.8:8080", "198.51.100.1")) {
		t.Fatal("trusted proxy client exceeded the existing 60-request limit")
	}
	if !allowSearchRequest(request("10.0.0.8:8080", "198.51.100.2")) {
		t.Fatal("a different trusted proxy client should have an independent limit")
	}
}

func TestSearchHistoryRetention(t *testing.T) {
	db := accountingTestDB(t)
	searchCleanup.Lock()
	searchCleanup.last = time.Time{}
	searchCleanup.Unlock()
	if _, err := db.Exec(`INSERT INTO search_queries(query,search_count,updated_at) VALUES('expired query',1,NOW()-INTERVAL '100 days')`); err != nil {
		t.Fatal(err)
	}
	recordSearchQuery(context.Background(), db, "Fresh Search")
	var expiredCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM search_queries WHERE query='expired query'`).Scan(&expiredCount); err != nil {
		t.Fatal(err)
	}
	if expiredCount != 0 {
		t.Fatal(fmt.Sprintf("retention left %d expired rows", expiredCount))
	}
}

func TestSeededProductArtworkFlowsThroughProductQueries(t *testing.T) {
	db := accountingTestDB(t)
	product := Product{Slug: "artwork-demo", Name: "Artwork Demo", Category: "Adventure", Platform: "PC", Region: "Global", Price: 400, Currency: "EUR", Cover: "violet", Description: "demo", ImageURL: "/images/products/artwork-demo.svg", Offers: []Offer{}}
	if err := seedProducts(context.Background(), db, []Product{product}); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadProduct(context.Background(), db, product.Slug)
	if err != nil || loaded.ImageURL != product.ImageURL {
		t.Fatalf("single product returned image %q, err=%v", loaded.ImageURL, err)
	}
	page, total, err := queryProducts(context.Background(), db, "artwork", productQueryOptions{Sort: "name", Limit: 24})
	if err != nil || total != 1 || len(page) != 1 || page[0].ImageURL != product.ImageURL {
		t.Fatalf("search product did not return seeded artwork: %#v total=%d err=%v", page, total, err)
	}
	apiJSON, err := json.Marshal(page[0])
	if err != nil || !strings.Contains(string(apiJSON), `"imageUrl":"/images/products/artwork-demo.svg"`) {
		t.Fatalf("product API model did not serialize its artwork URL: %s err=%v", apiJSON, err)
	}
	if _, err := db.Exec(`INSERT INTO products(slug,name,category,platform,region,price,currency,cover,description) VALUES('no-art','No Art','Puzzle','PC','Global',2,'EUR','pink','fallback')`); err != nil {
		t.Fatal(err)
	}
	missingArt, err := loadProduct(context.Background(), db, "no-art")
	if err != nil || missingArt.ImageURL != "" {
		t.Fatalf("missing artwork should stay empty for frontend fallback, got %q err=%v", missingArt.ImageURL, err)
	}
}
