package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func assertPublicIdentity(t *testing.T, data string) {
	t.Helper()
	for _, private := range []string{"@", `"email"`, `"passwordHash"`, `"balance"`, `"sellerId"`, `"seller_id"`} {
		if strings.Contains(data, private) {
			t.Fatal("private field or address in public response")
		}
	}
}

func TestSellerPrivacy(t *testing.T) {
	db := accountingTestDB(t)
	buyer, seller, _, _ := accountingFixture(t, db, 1000)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO search_queries(query,search_count) SELECT email,10 FROM users WHERE id=$1", seller)
	exec("INSERT INTO wishlist_items(user_id,product_slug) VALUES($1,'test-game')", buyer)
	exec("INSERT INTO product_reviews(order_item_id,order_id,product_slug,user_id,rating,title,body) SELECT id,order_id,product_slug,$1,5,'Game',seller FROM order_items", buyer)
	exec("INSERT INTO seller_offer_price_history(offer_id,product_slug,seller_id,seller_name,price,currency,available) SELECT id,product_slug,seller_id,seller,price,currency,true FROM offers")
	// Simulate the legacy schema with orders and offers already populated.
	exec("DROP VIEW public_offers")
	exec("ALTER TABLE users DROP COLUMN seller_display_name")
	exec("ALTER TABLE order_items DROP COLUMN seller_id")
	if err := migrateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	var name string
	var id int64
	if err := db.QueryRow("SELECT seller,seller_id FROM offers WHERE id='test-offer'").Scan(&name, &id); err != nil || id != seller || !strings.HasPrefix(name, "Seller-") || !sellerNamePattern.MatchString(name) {
		t.Fatal("missing stable public name or wrong owner")
	}
	var valid bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT FROM order_items WHERE seller_id=$1 AND seller=$2) AND EXISTS(SELECT FROM seller_offer_price_history WHERE seller_id=$1 AND seller_name=$2)`, seller, name).Scan(&valid); err != nil || !valid {
		t.Fatal("legacy sales or price history migration failed")
	}
	request := func(handler http.HandlerFunc, user int64, method, path, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if user != 0 {
			r = authenticatedTestRequest(t, db, user, method, path, strings.NewReader(body))
		}
		r.SetPathValue("slug", "test-game")
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != status {
			t.Fatalf("%s %s returned %d, want %d", method, path, w.Code, status)
		}
		assertPublicIdentity(t, w.Body.String())
		return w.Body.String()
	}
	profile := sellerProfileHandler(db)
	for _, tc := range []struct {
		id     int64
		status int
	}{{0, 401}, {buyer, 403}} {
		request(profile, tc.id, "GET", "/api/seller/profile", "", tc.status)
		request(profile, tc.id, "PATCH", "/api/seller/profile", `{"displayName":"Forbidden"}`, tc.status)
		request(sellerSalesHandler(db), tc.id, "GET", "/api/seller/sales", "", tc.status)
		request(sellerListingsHandler(db), tc.id, "GET", "/api/seller/listings", "", tc.status)
		request(adminUsersHandler(db), tc.id, "GET", "/api/admin/users", "", tc.status)
	}
	if !strings.Contains(request(profile, seller, "GET", "/api/seller/profile", "", 200), name) {
		t.Fatal("profile mismatch")
	}
	for _, bad := range []string{"", "x", "a@b.invalid", "Seller-fake", "<script>", "bad\nname", strings.Repeat("x", 33)} {
		body, _ := json.Marshal(sellerProfile{DisplayName: bad})
		request(profile, seller, "PATCH", "/api/seller/profile", string(body), 400)
	}
	request(profile, seller, "PATCH", "/api/seller/profile", `{"displayName":"North Shop"}`, 200)
	if err := migrateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT seller_id FROM offers WHERE seller='North Shop'").Scan(&id); err != nil || id != seller {
		t.Fatal("rename lost ownership")
	}
	// Old writers must not bypass the public projection.
	exec("UPDATE offers SET seller=(SELECT email FROM users WHERE id=$1)", seller)
	checkName := func(data string) {
		t.Helper()
		assertPublicIdentity(t, data)
		if !strings.Contains(data, "North Shop") {
			t.Fatal("missing public seller name")
		}
	}
	products, err := loadProducts(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	product, err := loadProduct(ctx, db, "test-game")
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{products, product} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		checkName(string(data))
	}
	checkName(request(productOffersHandler(db), 0, "GET", "/api/products/test-game/offers", "", 200))
	checkName(request(productSearchHandler(db, true), 0, "GET", "/api/search?q=test", "", 200))
	checkName(request(searchSuggestionsHandler(db), 0, "GET", "/api/search/suggestions", "", 200))
	checkName(request(wishlistHandler(db), buyer, "GET", "/api/wishlist", "", 200))
	request(productReviewsHandler(db), 0, "GET", "/api/products/test-game/reviews", "", 200)
	exec("UPDATE users SET email='updated@example.invalid' WHERE id=$1", seller)
	if !strings.Contains(request(sellerSalesHandler(db), seller, "GET", "/api/seller/sales", "", 200), "EN-ACCOUNTING-TEST") {
		t.Fatal("seller lost previous sale")
	}
	if !strings.Contains(request(accountActivityHandler(db), buyer, "GET", "/api/account/activity", "", 200), name) {
		t.Fatal("order snapshot changed")
	}
	exec("UPDATE order_items SET seller=(SELECT email FROM users WHERE id=$1)", seller)
	request(accountActivityHandler(db), buyer, "GET", "/api/account/activity", "", 200)
	if err := notifyOrderParties(ctx, db, "EN-ACCOUNTING-TEST"); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT user_id FROM notifications WHERE kind='seller_sale'").Scan(&id); err != nil || id != seller {
		t.Fatal("wrong sale recipient")
	}
}

func TestSellerSnapshotAtCheckout(t *testing.T) {
	db := accountingTestDB(t)
	cipher := testKeyCipher(t, 42)
	buyer, seller, offer := checkoutFixture(t, db, cipher)
	w := httptest.NewRecorder()
	checkoutHandler(db, cipher)(w, checkoutRequest(t, db, buyer, offer))
	var receipt Order
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || len(receipt.Items) != 1 {
		t.Fatal("checkout failed")
	}
	var name string
	var owner int64
	if err := db.QueryRow("SELECT seller,seller_id FROM order_items WHERE order_id=$1", receipt.OrderID).Scan(&name, &owner); err != nil || owner != seller || name != string(receipt.Items[0].Seller) || !strings.HasPrefix(name, "Seller-") {
		t.Fatal("checkout did not store safe identity")
	}
}
