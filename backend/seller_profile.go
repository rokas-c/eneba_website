package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// Older writers may still leave private labels in historical order snapshots.
type publicSellerName string

func (name publicSellerName) MarshalJSON() ([]byte, error) {
	label := strings.TrimSpace(string(name))
	if label == "" || strings.Contains(label, "@") {
		label = "Seller"
	}
	return json.Marshal(label)
}

// Never expose the account entity through a seller profile.
type sellerProfile struct {
	DisplayName string `json:"displayName"`
}

var sellerNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]{1,30}[A-Za-z0-9]$`)

func sellerProfileHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := requireKeySeller(w, r, db)
		if !ok {
			return
		}
		var profile sellerProfile
		if r.Method == http.MethodGet {
			if err := db.QueryRowContext(r.Context(), "SELECT seller_display_name FROM users WHERE id=$1", user.ID).Scan(&profile.DisplayName); err != nil {
				writeJSON(w, 500, map[string]string{"error": "could not load seller profile"})
				return
			}
			writeJSON(w, 200, profile)
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&profile) != nil || decoder.Decode(new(any)) != io.EOF || !sellerNamePattern.MatchString(profile.DisplayName) || strings.HasPrefix(strings.ToLower(profile.DisplayName), "seller-") {
			writeJSON(w, 400, map[string]string{"error": "Use 3–32 letters or digits with optional internal spaces, underscores or hyphens. Seller- is reserved."})
			return
		}
		var pgErr *pgconn.PgError
		_, err := db.ExecContext(r.Context(), `WITH renamed AS (
			UPDATE users SET seller_display_name=$1 WHERE id=$2 RETURNING id,seller_display_name
		) UPDATE offers o SET seller=r.seller_display_name FROM renamed r WHERE o.seller_id=r.id`, profile.DisplayName, user.ID)
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeJSON(w, 409, map[string]string{"error": "that public name is taken"})
			return
		}
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "could not update seller profile"})
			return
		}
		writeJSON(w, 200, profile)
	}
}
