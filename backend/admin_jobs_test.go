package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJobAdminEndpointsRequireAuthentication(t *testing.T) {
	handlers := []struct {
		name    string
		handler http.HandlerFunc
		method  string
		path    string
	}{
		{"list", adminJobsHandler(nil), http.MethodGet, "/api/admin/jobs"},
		{"statistics", adminJobStatisticsHandler(nil), http.MethodGet, "/api/admin/jobs/statistics"},
		{"details", adminJobDetailsHandler(nil), http.MethodGet, "/api/admin/jobs/1"},
		{"retry", retryAdminJobHandler(nil), http.MethodPost, "/api/admin/jobs/1/retry"},
		{"cancel", cancelAdminJobHandler(nil), http.MethodPost, "/api/admin/jobs/1/cancel"},
	}
	for _, item := range handlers {
		t.Run(item.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(item.method, item.path, nil)
			item.handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d; want %d", recorder.Code, http.StatusUnauthorized)
			}
		})
	}
}
