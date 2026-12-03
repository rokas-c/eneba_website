package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPricePeriodFilters(t *testing.T) {
	cases := []struct {
		value, interval string
		valid           bool
	}{
		{"", "", true}, {"all", "", true}, {"7d", "7 days", true},
		{"30d", "30 days", true}, {"90d", "90 days", true}, {"180d", "180 days", true},
		{"365d", "", false},
	}
	for _, test := range cases {
		t.Run(test.value, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/?period="+test.value, nil)
			_, interval, valid := pricePeriod(r)
			if valid != test.valid || interval != test.interval {
				t.Fatalf("got (%q, %v), want (%q, %v)", interval, valid, test.interval, test.valid)
			}
		})
	}
}

func TestPriceEndpointsRejectInvalidFilters(t *testing.T) {
	handlers := []struct {
		name    string
		handler func() http.HandlerFunc
		path    string
	}{
		{"history period", func() http.HandlerFunc { return priceHistoryHandler(nil) }, "/api/products/sample/price-history?period=365d"},
		{"statistics period", func() http.HandlerFunc { return productPriceStatisticsHandler(nil) }, "/api/products/sample/price-statistics?period=365d"},
		{"insights period", func() http.HandlerFunc { return productPriceInsightsHandler(nil) }, "/api/products/sample/price-insights?period=365d"},
		{"offer limit", func() http.HandlerFunc { return offerPriceHistoryHandler(nil) }, "/api/offers/sample/price-history?limit=501"},
		{"offer offset", func() http.HandlerFunc { return offerPriceHistoryHandler(nil) }, "/api/offers/sample/price-history?offset=-1"},
	}
	for _, test := range handlers {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", test.path, nil)
			r.SetPathValue("slug", "sample")
			r.SetPathValue("id", "sample")
			w := httptest.NewRecorder()
			test.handler()(w, r)
			if w.Code != 400 {
				t.Fatalf("got status %d, want 400; response: %s", w.Code, w.Body.String())
			}
		})
	}
}
