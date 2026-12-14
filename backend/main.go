package main

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"

	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

import _ "github.com/jackc/pgx/v5/stdlib"

type Offer struct {
	ID       string           `json:"id"`
	Seller   publicSellerName `json:"seller"`
	Price    Money            `json:"price"`
	Currency string           `json:"currency"`
	Region   string           `json:"region"`
	Delivery string           `json:"delivery"`
}

type Product struct {
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Category    string  `json:"category"`
	Platform    string  `json:"platform"`
	Region      string  `json:"region"`
	Price       Money   `json:"price"`
	Currency    string  `json:"currency"`
	Cover       string  `json:"cover"`
	Description string  `json:"description"`
	ImageURL    string  `json:"imageUrl"`
	Offers      []Offer `json:"offers"`
}

type HomepageItem struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Href        string `json:"href"`
	Theme       string `json:"theme"`
}

type HomepageBlock struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Position    int            `json:"position"`
	Eyebrow     string         `json:"eyebrow"`
	Title       string         `json:"title"`
	AccentText  string         `json:"accentText"`
	Description string         `json:"description"`
	CTALabel    string         `json:"ctaLabel"`
	CTAHref     string         `json:"ctaHref"`
	Theme       string         `json:"theme"`
	Items       []HomepageItem `json:"items"`
	Products    []Product      `json:"products"`
}

type CartLine struct {
	ProductSlug string `json:"productSlug"`
	OfferID     string `json:"offerId"`
}

type CheckoutRequest struct {
	Items                     []CartLine `json:"items"`
	AcknowledgePlatformRegion bool       `json:"acknowledgePlatformRegion"`
}

type PurchasedItem struct {
	ProductName string           `json:"productName"`
	Platform    string           `json:"platform"`
	Seller      publicSellerName `json:"seller"`
	Region      string           `json:"region"`
	Price       Money            `json:"price"`
	Currency    string           `json:"currency"`
	Key         string           `json:"key"`
}

type Order struct {
	OrderID  string          `json:"orderId"`
	Email    string          `json:"email"`
	Total    Money           `json:"total"`
	Currency string          `json:"currency"`
	Balance  Money           `json:"balance"`
	Items    []PurchasedItem `json:"items"`
}

var sampleProducts = []Product{
	{
		Slug: "last-orbit", Name: "The Last Orbit", Category: "Adventure", Platform: "PC", Region: "Global", Price: 1249, Currency: "EUR", Cover: "violet", ImageURL: "/images/products/last-orbit.svg",
		Description: "A sample adventure listing used to shape the marketplace product page.",
		Offers: []Offer{
			{ID: "orbit-1", Seller: "Northstar Keys", Price: 1249, Currency: "EUR", Region: "Global", Delivery: "Instant delivery"},
			{ID: "orbit-2", Seller: "Pixel Harbor", Price: 1315, Currency: "EUR", Region: "EU", Delivery: "Instant delivery"},
		},
	},
	{
		Slug: "neon-rally", Name: "Neon Rally", Category: "Racing", Platform: "PlayStation 5", Region: "EU", Price: 1999, Currency: "EUR", Cover: "coral", ImageURL: "/images/products/neon-rally.svg",
		Description: "A sample racing listing with placeholder regional offers for comparison.",
		Offers: []Offer{
			{ID: "rally-1", Seller: "Brightside Digital", Price: 1999, Currency: "EUR", Region: "EU", Delivery: "Instant delivery"},
			{ID: "rally-2", Seller: "Key Corner", Price: 2149, Currency: "EUR", Region: "EU", Delivery: "Instant delivery"},
		},
	},
	{
		Slug: "moss-and-moon", Name: "Moss & Moon", Category: "Indie", Platform: "Nintendo Switch", Region: "Global", Price: 875, Currency: "EUR", Cover: "mint", ImageURL: "/images/products/moss-and-moon.svg",
		Description: "A sample indie listing for the placeholder digital game catalog.",
		Offers: []Offer{
			{ID: "moss-1", Seller: "Little Lantern", Price: 875, Currency: "EUR", Region: "Global", Delivery: "Instant delivery"},
			{ID: "moss-2", Seller: "Northstar Keys", Price: 910, Currency: "EUR", Region: "EU", Delivery: "Instant delivery"},
		},
	},
	{
		Slug: "pixel-bistro", Name: "Pixel Bistro", Category: "Simulation", Platform: "PC", Region: "EU", Price: 1420, Currency: "EUR", Cover: "gold", ImageURL: "/images/products/pixel-bistro.svg",
		Description: "A sample simulation listing. Seller offers are temporary demo data.",
		Offers: []Offer{
			{ID: "bistro-1", Seller: "Key Corner", Price: 1420, Currency: "EUR", Region: "EU", Delivery: "Instant delivery"},
			{ID: "bistro-2", Seller: "Pixel Harbor", Price: 1500, Currency: "EUR", Region: "Global", Delivery: "Instant delivery"},
		},
	},
	{
		Slug: "echoes-of-aether", Name: "Echoes of Aether", Category: "Role-playing", Platform: "Xbox Series X|S", Region: "Global", Price: 2600, Currency: "EUR", Cover: "blue", ImageURL: "/images/products/echoes-of-aether.svg",
		Description: "A sample role-playing listing with two fictional seller offers.",
		Offers: []Offer{
			{ID: "echoes-1", Seller: "Brightside Digital", Price: 2600, Currency: "EUR", Region: "Global", Delivery: "Instant delivery"},
			{ID: "echoes-2", Seller: "Little Lantern", Price: 2750, Currency: "EUR", Region: "EU", Delivery: "Instant delivery"},
		},
	},
	{
		Slug: "afterlight", Name: "Afterlight", Category: "Puzzle", Platform: "PC", Region: "Global", Price: 599, Currency: "EUR", Cover: "pink", ImageURL: "/images/products/afterlight.svg",
		Description: "A sample puzzle listing for early product page and offer layout work.",
		Offers: []Offer{
			{ID: "afterlight-1", Seller: "Pixel Harbor", Price: 599, Currency: "EUR", Region: "Global", Delivery: "Instant delivery"},
			{ID: "afterlight-2", Seller: "Key Corner", Price: 640, Currency: "EUR", Region: "EU", Delivery: "Instant delivery"},
		},
	},
}

func main() {
	trustRenderProxy = strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_RENDER_PROXY")), "true")
	keyCipher, err := newKeyCipher(os.Getenv("KEY_ENCRYPTION_KEY"))
	if err != nil {
		log.Fatal("invalid or missing key encryption configuration")
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		log.Fatal("open database failed")
	}
	defer db.Close()
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatal("connect to PostgreSQL failed")
	}
	if os.Getenv("SCHEMA_MANAGED_EXTERNALLY") != "true" {
		if err := migrateDatabase(ctx, db); err != nil {
			log.Fatal("apply database schema failed")
		}
	}
	if err := migrateLegacyOfferKeys(ctx, db, keyCipher); err != nil {
		log.Fatal("migrate legacy offer keys failed")
	}
	if err := migrateStoredKeys(ctx, db, keyCipher); err != nil {
		log.Fatal("encrypt stored keys failed")
	}
	if err := seedProducts(ctx, db, sampleProducts); err != nil {
		log.Fatal("seed sample products failed")
	}
	if err := seedHomepage(ctx, db); err != nil {
		log.Fatal("seed homepage blocks failed")
	}
	startBackgroundQueue(context.Background(), db)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/auth/register", registerHandler(db))
	mux.HandleFunc("POST /api/auth/login", loginHandler(db))
	mux.HandleFunc("POST /api/auth/logout", logoutHandler(db))
	mux.HandleFunc("GET /api/auth/me", currentUserHandler(db))
	mux.HandleFunc("GET /api/seller/profile", sellerProfileHandler(db))
	mux.HandleFunc("PATCH /api/seller/profile", sellerProfileHandler(db))
	mux.HandleFunc("GET /api/seller/listings", sellerListingsHandler(db))
	mux.HandleFunc("POST /api/seller/listings", createSellerListingHandler(db, keyCipher))
	mux.HandleFunc("PATCH /api/seller/listings/{id}", updateSellerListingHandler(db))
	mux.HandleFunc("DELETE /api/seller/listings/{id}", deleteSellerListingHandler(db))
	mux.HandleFunc("GET /api/seller/sales", sellerSalesHandler(db))
	mux.HandleFunc("GET /api/wallet", walletHandler(db))
	mux.HandleFunc("POST /api/wallet/deposit", demoDepositHandler(db))
	mux.HandleFunc("GET /api/account/activity", accountActivityHandler(db))
	mux.HandleFunc("GET /api/account/orders/{id}", accountOrderHandler(db, keyCipher))
	mux.HandleFunc("GET /api/wishlist", wishlistHandler(db))
	mux.HandleFunc("POST /api/wishlist/items", addWishlistItemHandler(db))
	mux.HandleFunc("PATCH /api/wishlist/items/{id}", updateWishlistItemHandler(db))
	mux.HandleFunc("DELETE /api/wishlist/items/{id}", deleteWishlistItemHandler(db))
	mux.HandleFunc("GET /api/notifications", notificationsHandler(db))
	mux.HandleFunc("PATCH /api/notifications/{id}/read", readNotificationHandler(db))
	mux.HandleFunc("PATCH /api/notifications/read-all", readAllNotificationsHandler(db))
	mux.HandleFunc("GET /api/products/{slug}/price-history", priceHistoryHandler(db))
	mux.HandleFunc("GET /api/products/{slug}/price-statistics", productPriceStatisticsHandler(db))
	mux.HandleFunc("GET /api/products/{slug}/price-insights", productPriceInsightsHandler(db))
	mux.HandleFunc("GET /api/products/{slug}/offers", productOffersHandler(db))
	mux.HandleFunc("GET /api/products/{slug}/reviews", productReviewsHandler(db))
	mux.HandleFunc("POST /api/products/{slug}/reviews", createProductReviewHandler(db))
	mux.HandleFunc("GET /api/offers/{id}/price-history", offerPriceHistoryHandler(db))
	mux.HandleFunc("POST /api/account/reports", reportIssueHandler(db))
	mux.HandleFunc("POST /api/account/refunds", requestRefundHandler(db))
	mux.HandleFunc("POST /api/account/password", changePasswordHandler(db))
	mux.HandleFunc("GET /api/admin/reports", adminReportsHandler(db))
	mux.HandleFunc("PATCH /api/admin/reports/{id}", updateAdminReportHandler(db))
	mux.HandleFunc("GET /api/admin/overview", adminOverviewHandler(db))
	mux.HandleFunc("GET /api/admin/users", adminUsersHandler(db))
	mux.HandleFunc("PATCH /api/admin/users/{id}", updateAdminUserHandler(db))
	mux.HandleFunc("GET /api/admin/products", adminProductsHandler(db))
	mux.HandleFunc("PATCH /api/admin/products/{slug}", updateAdminProductHandler(db))
	mux.HandleFunc("GET /api/admin/orders", adminOrdersHandler(db))
	mux.HandleFunc("PATCH /api/admin/orders/{id}", cancelAdminOrderHandler(db))
	mux.HandleFunc("GET /api/admin/refunds", adminRefundsHandler(db))
	mux.HandleFunc("PATCH /api/admin/refunds/{id}", updateAdminRefundHandler(db))
	mux.HandleFunc("GET /api/admin/activity", adminAuditHandler(db))
	mux.HandleFunc("GET /api/admin/jobs", adminJobsHandler(db))
	mux.HandleFunc("GET /api/admin/jobs/statistics", adminJobStatisticsHandler(db))
	mux.HandleFunc("GET /api/admin/jobs/{id}", adminJobDetailsHandler(db))
	mux.HandleFunc("POST /api/admin/jobs/{id}/retry", retryAdminJobHandler(db))
	mux.HandleFunc("POST /api/admin/jobs/{id}/cancel", cancelAdminJobHandler(db))
	mux.HandleFunc("GET /api/products/filters", func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.QueryContext(r.Context(), `SELECT DISTINCT platform,region FROM products WHERE moderation_status='approved' ORDER BY platform,region`)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load product filters"})
			return
		}
		platformSet, regionSet := map[string]bool{}, map[string]bool{}
		for rows.Next() {
			var platform, region string
			if err := rows.Scan(&platform, &region); err != nil {
				rows.Close()
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load product filters"})
				return
			}
			platformSet[platform], regionSet[region] = true, true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load product filters"})
			return
		}
		rows.Close()
		platforms, regions := make([]string, 0, len(platformSet)), make([]string, 0, len(regionSet))
		for platform := range platformSet {
			platforms = append(platforms, platform)
		}
		for region := range regionSet {
			regions = append(regions, region)
		}
		sort.Strings(platforms)
		sort.Strings(regions)
		writeJSON(w, http.StatusOK, map[string][]string{"platforms": platforms, "regions": regions})
	})
	mux.HandleFunc("GET /api/products", func(w http.ResponseWriter, r *http.Request) {
		options, err := productListOptions(r, false)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		items, total, err := queryProducts(r.Context(), db, "", options)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load products"})
			return
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		writeJSON(w, http.StatusOK, items)
	})
	mux.HandleFunc("GET /api/homepage", func(w http.ResponseWriter, r *http.Request) {
		blocks, err := loadHomepage(r.Context(), db)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load homepage"})
			return
		}
		writeJSON(w, http.StatusOK, blocks)
	})
	mux.HandleFunc("GET /api/products/{slug}", func(w http.ResponseWriter, r *http.Request) {
		product, err := loadProduct(r.Context(), db, r.PathValue("slug"))
		if err != nil {
			if err == sql.ErrNoRows {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": "product not found"})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load product"})
			return
		}
		writeJSON(w, http.StatusOK, product)
	})
	mux.HandleFunc("GET /api/search", productSearchHandler(db, true))
	mux.HandleFunc("GET /api/search/suggestions", searchSuggestionsHandler(db))
	mux.HandleFunc("POST /api/checkout", checkoutHandler(db, keyCipher))
	mux.Handle("/api", http.NotFoundHandler())
	mux.Handle("/api/", http.NotFoundHandler())

	frontendDir := os.Getenv("FRONTEND_DIST_DIR")
	if frontendDir == "" {
		frontendDir = "../frontend/dist"
	}
	mux.Handle("/", frontendHandler(frontendDir))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server := newHTTPServer(":"+port, mux)
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		log.Fatal("API listener setup failed")
	}
	shutdownSignals := make(chan os.Signal, 1)
	signal.Notify(shutdownSignals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(shutdownSignals)
	log.Print("API listening")
	if err := serveHTTP(server, listener, shutdownSignals); err != nil {
		log.Fatal("HTTP server failed")
	}
}

var privateAssetExtensions = map[string]bool{
	".pem": true, ".key": true, ".p12": true, ".pfx": true, ".log": true, ".sql": true, ".bak": true,
}

func frontendHandler(directory string) http.Handler {
	files := os.DirFS(directory)
	fileServer := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" || name == "." {
			serveFrontendIndex(w, files)
			return
		}
		lower := strings.ToLower(name)
		if strings.Contains("/"+name, "/.") || strings.Contains(lower, ".env.") || strings.HasSuffix(lower, ".env") ||
			strings.ContainsAny(name, "\\:") || privateAssetExtensions[path.Ext(lower)] {
			http.NotFound(w, r)
			return
		}
		if fs.ValidPath(name) {
			if info, err := fs.Stat(files, name); err == nil && !info.IsDir() {
				r.URL.Path = "/" + name
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		serveFrontendIndex(w, files)
	})
}

func serveFrontendIndex(w http.ResponseWriter, files fs.FS) {
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(index)
}

var checkoutKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

func checkoutHandler(db *sql.DB, keyCipher *keyCipher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := userFromRequest(r.Context(), db, r)
		if err != nil {
			if err == sql.ErrNoRows {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to purchase"})
			} else {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify sign in"})
			}
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request CheckoutRequest
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid checkout request"})
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if len(r.Header.Values("Idempotency-Key")) != 1 || !checkoutKeyPattern.MatchString(key) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a valid Idempotency-Key is required"})
			return
		}
		payload, err := json.Marshal(request)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid checkout request"})
			return
		}
		hash := sha256.Sum256(payload)

		orderID, err := demoKey()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not create demo order"})
			return
		}
		order := Order{OrderID: "EN-" + orderID[:16], Email: user.Email, Currency: "EUR", Items: make([]PurchasedItem, 0, len(request.Items))}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not start checkout"})
			return
		}
		defer tx.Rollback()
		// The unique index waits for a competing transaction. A rollback frees the key.
		err = tx.QueryRowContext(r.Context(), `INSERT INTO orders(id,user_id,email,total,currency,idempotency_key,checkout_hash)
			VALUES ($1,$2,$3,0,$4,$5,$6) ON CONFLICT (user_id,idempotency_key) DO NOTHING RETURNING id`,
			order.OrderID, user.ID, order.Email, order.Currency, key, hash[:]).Scan(&order.OrderID)
		if errors.Is(err, sql.ErrNoRows) {
			replayCheckout(w, r, tx, keyCipher, user.ID, key, hash[:])
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not reserve checkout"})
			return
		}
		if !request.AcknowledgePlatformRegion {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "confirm the platform and region for each item before purchasing"})
			return
		}
		if len(request.Items) == 0 || len(request.Items) > 10 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cart must contain between 1 and 10 items"})
			return
		}

		type purchase struct {
			line     CartLine
			item     PurchasedItem
			sellerID sql.NullInt64
		}
		purchases := make([]purchase, 0, len(request.Items))

		for _, line := range request.Items {
			var current purchase
			current.line = line
			err := tx.QueryRowContext(r.Context(), `SELECT p.name, p.platform, o.seller, o.region, o.price, o.currency, o.seller_id
			FROM products p JOIN public_offers o ON o.product_slug = p.slug
			WHERE p.slug = $1 AND p.moderation_status = 'approved' AND o.id = $2 FOR SHARE OF p FOR UPDATE OF o`, line.ProductSlug, line.OfferID).
				Scan(&current.item.ProductName, &current.item.Platform, &current.item.Seller, &current.item.Region,
					&current.item.Price, &current.item.Currency, &current.sellerID)
			if err != nil {
				if err == sql.ErrNoRows {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cart contains an unknown product offer"})
				} else {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not verify cart offer"})
				}
				return
			}
			if current.sellerID.Valid && current.sellerID.Int64 == user.ID {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "you cannot purchase your own listing"})
				return
			}
			if current.item.Currency != order.Currency {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "checkout requires EUR offers"})
				return
			}
			order.Total, err = order.Total.addUnits(current.item.Price, 1)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "order exceeds the supported total"})
				return
			}
			purchases = append(purchases, current)
		}

		var newBalance Money
		err = tx.QueryRowContext(r.Context(), `UPDATE users SET balance = balance - $1 WHERE id = $2 AND balance >= $1 RETURNING balance`, order.Total, user.ID).Scan(&newBalance)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusPaymentRequired, map[string]string{"error": "not enough balance; add balance in your wallet and try again"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not update your balance"})
			return
		}
		order.Balance = newBalance
		if _, err := tx.ExecContext(r.Context(), `UPDATE orders SET total=$2, checkout_balance=$3 WHERE id=$1`, order.OrderID, order.Total, order.Balance); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save order"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO wallet_transactions (user_id, kind, amount, order_id) VALUES ($1, 'purchase', $2, $3)`, user.ID, order.Total, order.OrderID); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save wallet transaction"})
			return
		}
		for _, current := range purchases {
			item := current.item
			if current.sellerID.Valid {
				var inventoryID int64
				var encrypted bool
				var storedKey string
				if err := tx.QueryRowContext(r.Context(), `SELECT id, key_code, key_encrypted FROM offer_inventory
					WHERE offer_id = $1 AND sold_order_id IS NULL ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`, current.line.OfferID).
					Scan(&inventoryID, &storedKey, &encrypted); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						writeJSON(w, http.StatusConflict, map[string]string{"error": "this listing has sold out; refresh your cart"})
					} else {
						writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not reserve the listed key"})
					}
					return
				}
				item.Key, err = keyCipher.decrypt(storedKey, encrypted)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the listed key"})
					return
				}
				if _, err := tx.ExecContext(r.Context(), `UPDATE offer_inventory SET sold_order_id = $1 WHERE id = $2`, order.OrderID, inventoryID); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not reserve the listed key"})
					return
				}
				if _, err := creditWallet(r.Context(), tx, current.sellerID.Int64, item.Price); errors.Is(err, errWalletLimit) {
					writeJSON(w, http.StatusConflict, map[string]string{"error": "cannot credit the seller above the wallet limit"})
					return
				} else if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not credit the seller"})
					return
				}
				if _, err := tx.ExecContext(r.Context(), `INSERT INTO wallet_transactions (user_id, kind, amount, order_id) VALUES ($1, 'sale', $2, $3)`, current.sellerID.Int64, item.Price, order.OrderID); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save seller transaction"})
					return
				}
				var remaining int
				if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM offer_inventory WHERE offer_id = $1 AND sold_order_id IS NULL`, current.line.OfferID).Scan(&remaining); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not check listing stock"})
					return
				}
				if remaining == 0 {
					if err := recordOfferPriceTx(r.Context(), tx, current.line.OfferID, false); err != nil {
						writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not preserve offer price history"})
						return
					}
					if _, err := tx.ExecContext(r.Context(), `DELETE FROM offers WHERE id = $1`, current.line.OfferID); err != nil {
						writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not remove sold out listing"})
						return
					}
					if err := recordProductSnapshotTx(r.Context(), tx, current.line.ProductSlug); err != nil {
						writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not record product price history"})
						return
					}
				}
			} else {
				key, err := demoKey()
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not generate demo key"})
					return
				}
				item.Key = "DEMO-" + key
			}
			order.Items = append(order.Items, item)
			storedKey, err := keyCipher.encrypt(item.Key)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not protect the purchased key"})
				return
			}
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO order_items (order_id, product_slug, product_name, platform, seller, region, price, currency, demo_key, key_encrypted, seller_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, TRUE, $10)`, order.OrderID, current.line.ProductSlug, item.ProductName, item.Platform, item.Seller, item.Region, item.Price, item.Currency, storedKey, current.sellerID); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save order items"})
				return
			}
		}
		if err := enqueueJobTx(r.Context(), tx, jobOrderNotifications, map[string]string{"orderId": order.OrderID}, 10, "order:"+order.OrderID+":notifications"); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not queue order notifications"})
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not finish demo order"})
			return
		}
		writeJSON(w, http.StatusOK, order)
	}
}

// Read the original receipt, including its balance, without storing a second copy of delivered keys.
func replayCheckout(w http.ResponseWriter, r *http.Request, tx *sql.Tx, cipher *keyCipher, userID int64, key string, hash []byte) {
	fail := func() {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not retrieve checkout"})
	}
	var order Order
	var matches, completed bool
	err := tx.QueryRowContext(r.Context(), `SELECT id,email,total,currency,checkout_balance,checkout_hash=$3,order_status='completed'
		FROM orders WHERE user_id=$1 AND idempotency_key=$2 FOR SHARE`, userID, key, hash).
		Scan(&order.OrderID, &order.Email, &order.Total, &order.Currency, &order.Balance, &matches, &completed)
	if err != nil {
		fail()
		return
	}
	if !matches {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "idempotency key already used for a different checkout"})
		return
	}
	if !completed {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "order is no longer completed; check your activity"})
		return
	}
	rows, err := tx.QueryContext(r.Context(), `SELECT product_name,platform,seller,region,price,currency,demo_key,key_encrypted
		FROM order_items WHERE order_id=$1 ORDER BY id`, order.OrderID)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	for rows.Next() {
		var item PurchasedItem
		var stored string
		var encrypted bool
		if err := rows.Scan(&item.ProductName, &item.Platform, &item.Seller, &item.Region, &item.Price, &item.Currency, &stored, &encrypted); err != nil {
			fail()
			return
		}
		item.Key, err = cipher.decrypt(stored, encrypted)
		if err != nil {
			fail()
			return
		}
		order.Items = append(order.Items, item)
	}
	if rows.Err() != nil || len(order.Items) == 0 {
		fail()
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func demoKey() (string, error) {
	bytes := make([]byte, 12)
	if _, err := cryptorand.Read(bytes); err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(bytes)), nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print("write JSON response failed")
	}
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, target any, maxBytes int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("request must contain one JSON value")
	}
	return nil
}
