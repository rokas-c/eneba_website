package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestPasswordChangeRevokesAllSessionsAndAllowsOnlyNewPassword(t *testing.T) {
	db := accountingTestDB(t)
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("OldPassword123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	var userID int64
	if err := db.QueryRow(`INSERT INTO users(email,password_hash) VALUES('session-owner@test.invalid',$1) RETURNING id`, string(passwordHash)).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	currentCookie := testSessionCookie(t, db, userID)
	otherDeviceCookie := testSessionCookie(t, db, userID)
	assertProtectedStatus(t, db, currentCookie, http.StatusOK)
	assertProtectedStatus(t, db, otherDeviceCookie, http.StatusOK)

	passwordMux := http.NewServeMux()
	passwordMux.HandleFunc("POST /api/account/password", changePasswordHandler(db))
	passwordResponse := httptest.NewRecorder()
	passwordRequest := httptest.NewRequest(http.MethodPost, "/api/account/password", strings.NewReader(`{"currentPassword":"OldPassword123","newPassword":"NewPassword456"}`))
	passwordRequest.AddCookie(currentCookie)
	passwordMux.ServeHTTP(passwordResponse, passwordRequest)
	if passwordResponse.Code != http.StatusOK {
		t.Fatalf("password change failed: status=%d body=%s", passwordResponse.Code, passwordResponse.Body.String())
	}
	clearedCookie := responseCookie(passwordResponse, sessionCookieName)
	if clearedCookie == nil || clearedCookie.Value != "" || clearedCookie.MaxAge >= 0 {
		t.Fatalf("password change did not expire the current browser cookie: %#v", clearedCookie)
	}
	var sessionCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE user_id=$1`, userID).Scan(&sessionCount); err != nil {
		t.Fatal(err)
	}
	if sessionCount != 0 {
		t.Fatalf("password change left %d active sessions", sessionCount)
	}
	assertProtectedStatus(t, db, currentCookie, http.StatusUnauthorized)
	assertProtectedStatus(t, db, otherDeviceCookie, http.StatusUnauthorized)

	oldLogin := loginTestRequest(db, `{"email":"session-owner@test.invalid","password":"OldPassword123"}`)
	if oldLogin.Code != http.StatusUnauthorized {
		t.Fatalf("old password login returned %d, want unauthorized", oldLogin.Code)
	}
	newLogin := loginTestRequest(db, `{"email":"session-owner@test.invalid","password":"NewPassword456"}`)
	if newLogin.Code != http.StatusOK {
		t.Fatalf("new password login failed: status=%d body=%s", newLogin.Code, newLogin.Body.String())
	}
	newCookie := responseCookie(newLogin, sessionCookieName)
	if newCookie == nil || newCookie.Value == "" {
		t.Fatal("successful login did not issue a session cookie")
	}
	assertProtectedStatus(t, db, newCookie, http.StatusOK)
}

func TestExpiredAndLoggedOutSessionsCannotAccessProtectedEndpoints(t *testing.T) {
	db := accountingTestDB(t)
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("Password123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	var userID int64
	if err := db.QueryRow(`INSERT INTO users(email,password_hash) VALUES('expiry-owner@test.invalid',$1) RETURNING id`, string(passwordHash)).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	login := loginTestRequest(db, `{"email":"expiry-owner@test.invalid","password":"Password123"}`)
	if login.Code != http.StatusOK {
		t.Fatalf("login failed: status=%d body=%s", login.Code, login.Body.String())
	}
	cookie := responseCookie(login, sessionCookieName)
	assertProtectedStatus(t, db, cookie, http.StatusOK)

	logoutResponse := httptest.NewRecorder()
	logoutRequest := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutRequest.AddCookie(cookie)
	logoutHandler(db).ServeHTTP(logoutResponse, logoutRequest)
	if logoutResponse.Code != http.StatusOK {
		t.Fatalf("logout returned %d: %s", logoutResponse.Code, logoutResponse.Body.String())
	}
	assertProtectedStatus(t, db, cookie, http.StatusUnauthorized)

	expiredToken := "expired-session-test-token"
	if _, err := db.Exec(`INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,$2,NOW()-INTERVAL '1 second')`, hashSessionToken(expiredToken), userID); err != nil {
		t.Fatal(err)
	}
	expiredCookie := &http.Cookie{Name: sessionCookieName, Value: expiredToken}
	assertProtectedStatus(t, db, expiredCookie, http.StatusUnauthorized)
}

func testSessionCookie(t *testing.T, db *sql.DB, userID int64) *http.Cookie {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/", nil)
	response := httptest.NewRecorder()
	if err := startSession(response, request, db, userID); err != nil {
		t.Fatal(err)
	}
	cookie := responseCookie(response, sessionCookieName)
	if cookie == nil || cookie.Value == "" {
		t.Fatal("session creation did not issue a cookie")
	}
	return cookie
}

func responseCookie(response *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func loginTestRequest(db *sql.DB, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	loginHandler(db).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body)))
	return response
}

func assertProtectedStatus(t *testing.T, db *sql.DB, cookie *http.Cookie, want int) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/me", currentUserHandler(db))
	request := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != want {
		t.Fatalf("protected endpoint returned %d, want %d: %s", response.Code, want, response.Body.String())
	}
}
