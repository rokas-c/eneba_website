package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreateReviewRequiresSignIn(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/products/sample/reviews", nil)
	r.SetPathValue("slug", "sample")
	w := httptest.NewRecorder()
	createProductReviewHandler(nil)(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("got status %d, want %d", w.Code, http.StatusUnauthorized)
	}
}
