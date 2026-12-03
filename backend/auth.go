package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName = "eneba_session"
	sessionDuration   = 7 * 24 * time.Hour
)

type Account struct {
	ID      int64   `json:"id"`
	Email   string  `json:"email"`
	Role    string  `json:"role"`
	Balance float64 `json:"balance"`
}

type AuthResponse struct {
	User Account `json:"user"`
}

type Credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func registerHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !allowAuthRequest(w, r, "register") {
			return
		}
		var credentials Credentials
		if err := decodeCredentials(w, r, &credentials); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter a valid email and password"})
			return
		}
		email, err := normalizeEmail(credentials.Email)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter a valid email address"})
			return
		}
		if utf8.RuneCountInString(credentials.Password) < 8 || len(credentials.Password) > 72 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "password must be at least 8 characters and no more than 72 bytes"})
			return
		}
		passwordHash, err := bcrypt.GenerateFromPassword([]byte(credentials.Password), bcrypt.DefaultCost)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create account"})
			return
		}
		var user Account
		err = db.QueryRowContext(r.Context(), `INSERT INTO users (email, password_hash) VALUES ($1, $2)
			RETURNING id, email, role, balance`, email, string(passwordHash)).Scan(&user.ID, &user.Email, &user.Role, &user.Balance)
		if err != nil {
			var pgError *pgconn.PgError
			if errors.As(err, &pgError) && pgError.Code == "23505" {
				writeJSON(w, http.StatusConflict, map[string]string{"error": "an account with this email already exists"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create account"})
			return
		}
		if err := startSession(w, r, db, user.ID); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "account created but could not start a session; sign in to continue"})
			return
		}
		writeJSON(w, http.StatusCreated, AuthResponse{User: user})
	}
}

func loginHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !allowAuthRequest(w, r, "login") {
			return
		}
		var credentials Credentials
		if err := decodeCredentials(w, r, &credentials); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enter your email and password"})
			return
		}
		email, err := normalizeEmail(credentials.Email)
		if err != nil || len(credentials.Password) == 0 || len(credentials.Password) > 72 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "email or password is incorrect"})
			return
		}
		var user Account
		var passwordHash string
		var accountStatus string
		err = db.QueryRowContext(r.Context(), `SELECT id, email, role, balance, password_hash, account_status FROM users WHERE email = $1`, email).
			Scan(&user.ID, &user.Email, &user.Role, &user.Balance, &passwordHash, &accountStatus)
		if err == sql.ErrNoRows || (err == nil && (accountStatus != "active" || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(credentials.Password)) != nil)) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "email or password is incorrect"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not sign in"})
			return
		}
		if err := startSession(w, r, db, user.ID); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not start a session"})
			return
		}
		writeJSON(w, http.StatusOK, AuthResponse{User: user})
	}
}

func currentUserHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if err != nil {
			if err == sql.ErrNoRows {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to continue"})
			} else {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify sign in"})
			}
			return
		}
		writeJSON(w, http.StatusOK, AuthResponse{User: user})
	}
}

func logoutHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(sessionCookieName); err == nil {
			if _, err := db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, hashSessionToken(cookie.Value)); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not end session"})
				return
			}
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secureCookie(r), SameSite: http.SameSiteLaxMode})
		writeJSON(w, http.StatusOK, map[string]string{"status": "signed out"})
	}
}

func decodeCredentials(w http.ResponseWriter, r *http.Request, credentials *Credentials) error {
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(credentials); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("request must contain one JSON object")
	}
	return nil
}

func normalizeEmail(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) > 254 {
		return "", errors.New("email is too long")
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value {
		return "", errors.New("invalid email")
	}
	return strings.ToLower(value), nil
}

func startSession(w http.ResponseWriter, r *http.Request, db *sql.DB, userID int64) error {
	randomToken := make([]byte, 32)
	if _, err := rand.Read(randomToken); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(randomToken)
	expiresAt := time.Now().UTC().Add(sessionDuration)
	if _, err := db.ExecContext(r.Context(), `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, hashSessionToken(token), userID, expiresAt); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/", Expires: expiresAt,
		MaxAge: int(sessionDuration.Seconds()), HttpOnly: true, Secure: secureCookie(r), SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func userFromRequest(ctx context.Context, db *sql.DB, r *http.Request) (Account, error) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return Account{}, sql.ErrNoRows
	}
	var user Account
	err = db.QueryRowContext(ctx, `SELECT users.id, users.email, users.role, users.balance
		FROM sessions JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = $1 AND sessions.expires_at > NOW() AND users.account_status = 'active'`, hashSessionToken(cookie.Value)).
		Scan(&user.ID, &user.Email, &user.Role, &user.Balance)
	return user, err
}

func hashSessionToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func secureCookie(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}
