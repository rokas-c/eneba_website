package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func resetAuthRateBuckets(t *testing.T) {
	t.Helper()
	authRates.Lock()
	previous := authRates.buckets
	authRates.buckets = make(map[string]authRateBucket)
	authRates.Unlock()
	t.Cleanup(func() {
		authRates.Lock()
		authRates.buckets = previous
		authRates.Unlock()
	})
}

func TestAuthenticationRateLimitsAndWindowRecovery(t *testing.T) {
	limiter := authRateLimiter{buckets: make(map[string]authRateBucket)}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 10; i++ {
		if !limiter.allow("login", "192.0.2.1", now, 10) {
			t.Fatalf("login attempt %d was unexpectedly blocked", i+1)
		}
	}
	if limiter.allow("login", "192.0.2.1", now, 10) {
		t.Fatal("expected repeated login attempt to be limited")
	}
	if !limiter.allow("login", "192.0.2.2", now, 10) {
		t.Fatal("different client IP should have an independent limit")
	}
	for i := 0; i < 5; i++ {
		if !limiter.allow("register", "192.0.2.1", now, 5) {
			t.Fatalf("registration request %d was unexpectedly blocked", i+1)
		}
	}
	if limiter.allow("register", "192.0.2.1", now, 5) {
		t.Fatal("expected repeated registration request to be limited")
	}
	if !limiter.allow("login", "192.0.2.1", now.Add(authRateWindow), 10) {
		t.Fatal("rate limit did not recover after the window")
	}
}

func TestAuthenticationEndpointsReturn429WhenLimited(t *testing.T) {
	resetAuthRateBuckets(t)

	for _, test := range []struct {
		name    string
		handler http.HandlerFunc
		limit   int
	}{
		{name: "login", handler: loginHandler(nil), limit: 10},
		{name: "registration", handler: registerHandler(nil), limit: 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			for i := 0; i < test.limit; i++ {
				request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{"))
				request.RemoteAddr = "192.0.2.20:1234"
				response := httptest.NewRecorder()
				test.handler.ServeHTTP(response, request)
				if response.Code != http.StatusBadRequest {
					t.Fatalf("unlimited malformed request returned %d, want 400", response.Code)
				}
			}
			request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{"))
			request.RemoteAddr = "192.0.2.20:1234"
			response := httptest.NewRecorder()
			test.handler.ServeHTTP(response, request)
			if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") != "60" {
				t.Fatalf("rate-limited request returned %d with Retry-After %q", response.Code, response.Header().Get("Retry-After"))
			}
			if !strings.Contains(response.Body.String(), "too many authentication requests") {
				t.Fatalf("unexpected rate-limit response: %s", response.Body.String())
			}
		})
	}
}

func TestAuthenticationClientIPTrustsOnlyConfiguredRenderProxy(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	request.RemoteAddr = "203.0.113.8:1234"
	request.Header.Set("CF-Connecting-IP", "198.51.100.44")
	request.Header.Set("X-Forwarded-For", "198.51.100.99")
	if got := authClientIP(request, false); got != "203.0.113.8" {
		t.Fatalf("untrusted forwarded headers changed client IP to %q", got)
	}
	if got := authClientIP(request, true); got != "198.51.100.44" {
		t.Fatalf("trusted Render client IP was not used: %q", got)
	}
	request.Header.Set("CF-Connecting-IP", "attacker-value")
	if got := authClientIP(request, true); got != "203.0.113.8" {
		t.Fatalf("invalid trusted header did not safely fall back to peer IP: %q", got)
	}
}

func TestAuthenticationEndpointsStillRegisterAndLogin(t *testing.T) {
	db := accountingTestDB(t)
	resetAuthRateBuckets(t)

	registerResponse := httptest.NewRecorder()
	registerRequest := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader(`{"email":"rate-limit-user@test.invalid","password":"Password123"}`))
	registerRequest.RemoteAddr = "192.0.2.30:1234"
	registerHandler(db).ServeHTTP(registerResponse, registerRequest)
	if registerResponse.Code != http.StatusCreated || responseCookie(registerResponse, sessionCookieName) == nil {
		t.Fatalf("normal registration failed: status=%d body=%s", registerResponse.Code, registerResponse.Body.String())
	}

	loginResponse := httptest.NewRecorder()
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"email":"rate-limit-user@test.invalid","password":"Password123"}`))
	loginRequest.RemoteAddr = "192.0.2.30:1234"
	loginHandler(db).ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK || responseCookie(loginResponse, sessionCookieName) == nil {
		t.Fatalf("normal login failed: status=%d body=%s", loginResponse.Code, loginResponse.Body.String())
	}

	var sessions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&sessions); err != nil || sessions != 2 {
		t.Fatalf("expected registration and login sessions, got %d (err=%v)", sessions, err)
	}
}

func TestAuthenticationRateLimitDoesNotKeyOnEmail(t *testing.T) {
	limiter := authRateLimiter{buckets: make(map[string]authRateBucket)}
	now := time.Now()
	if !limiter.allow("login", "192.0.2.40", now, 1) {
		t.Fatal("first login attempt should pass")
	}
	if limiter.allow("login", "192.0.2.40", now, 1) {
		t.Fatal("limit should apply to the client regardless of attempted email")
	}
	if !limiter.allow("login", "192.0.2.41", now, 1) {
		t.Fatal("limit should not carry over to another client IP")
	}
}
