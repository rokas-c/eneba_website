package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMoneyExact(t *testing.T) {
	var a, b Money
	if json.Unmarshal([]byte("0.10"), &a) != nil || json.Unmarshal([]byte(`"0.20"`), &b) != nil {
		t.Fatal("valid input rejected")
	}
	sum, err := a.addUnits(b, 1)
	data, marshalErr := json.Marshal(sum)
	if err != nil || marshalErr != nil || sum != 30 || string(data) != `"0.30"` {
		t.Fatal("inexact sum")
	}
	if n, err := Money(0).addUnits(1999, 3); err != nil || n != 5997 {
		t.Fatal("quantity multiplication")
	}
	if v, err := parseMoney("99999999.99"); err != nil || v != maxMoney {
		t.Fatal("maximum rejected")
	}
	for _, input := range []string{"-1", "1.001", "1.000", "1e2", "null", "true", `""`, `" 5"`, `"+5"`, `"0."`, `"1,20"`, `"NaN"`, "100000000", "999999999999999999999999"} {
		if json.Unmarshal([]byte(input), &a) == nil {
			t.Errorf("accepted %s", input)
		}
	}
	for _, v := range []struct {
		sum, price Money
		qty        int64
	}{{maxMoney, 1, 1}, {0, 1, math.MaxInt64}, {0, -1, 1}, {0, 1, 0}, {0, 1, -1}} {
		if _, err := v.sum.addUnits(v.price, v.qty); err == nil {
			t.Fatal("invalid total accepted")
		}
	}
	if _, err := (maxMoney + 1).Value(); err == nil {
		t.Fatal("oversized SQL value accepted")
	}
	if topUpBonus(502) != 100 || topUpBonus(503) != 101 {
		t.Fatal("bonus rounding")
	}
	if priceChange(201, 200) != "0.5" || priceChange(199, 200) != "-0.5" {
		t.Fatal("price change")
	}
}

func TestMoneyPostgres(t *testing.T) {
	db := accountingTestDB(t)
	cipher := testKeyCipher(t, 37)
	buyer, seller, offer := checkoutFixture(t, db, cipher)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE users SET balance=0.29 WHERE id=$1", buyer)
	exec("UPDATE offers SET price=0.10")
	exec(`INSERT INTO offers(id,product_slug,seller,price,currency,region,delivery) VALUES('extra','checkout-game','demo',0.20,'EUR','Global','Instant')`)
	exec("UPDATE products SET price=99999999.99")
	if err := migrateDatabase(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var product, first, second Money
	if err := db.QueryRow(`SELECT price,(SELECT price FROM offers WHERE id=$1),(SELECT price FROM offers WHERE id='extra') FROM products WHERE slug='checkout-game'`, offer).Scan(&product, &first, &second); err != nil || product != maxMoney || first != 10 || second != 20 {
		t.Fatal("migration changed existing prices")
	}
	balance := func(id int64, want Money) {
		t.Helper()
		var got Money
		if err := db.QueryRow("SELECT balance FROM users WHERE id=$1", id).Scan(&got); err != nil || got != want {
			t.Fatalf("balance got %d cents, want %d", got, want)
		}
	}
	balance(buyer, 29)
	checkout := func(status int) {
		t.Helper()
		req := authenticatedTestRequest(t, db, buyer, http.MethodPost, "/api/checkout", strings.NewReader(`{"items":[{"productSlug":"checkout-game","offerId":"checkout-seller-offer"},{"productSlug":"checkout-game","offerId":"extra"}],"acknowledgePlatformRegion":true}`))
		req.Header.Set("Idempotency-Key", "exact-cart")
		w := httptest.NewRecorder()
		checkoutHandler(db, cipher)(w, req)
		if w.Code != status {
			t.Fatalf("checkout status %d, want %d", w.Code, status)
		}
		if status == 200 && !strings.Contains(w.Body.String(), `"total":"0.30"`) {
			t.Fatal("unexpected receipt total")
		}
	}
	exec("UPDATE offers SET price=99999999.99 WHERE id='extra'")
	checkout(400)
	exec("UPDATE offers SET price=0.20 WHERE id='extra'")
	checkout(402)
	balance(buyer, 29)
	exec("UPDATE users SET balance=0.30 WHERE id=$1", buyer)
	exec("UPDATE users SET balance=99999999.99 WHERE id=$1", seller)
	checkout(409)
	balance(buyer, 30)
	balance(seller, maxMoney)
	exec("UPDATE users SET balance=20 WHERE id=$1", seller)
	checkout(200)
	// Reapply the schema to a populated ledger, then retry the original purchase.
	if err := migrateDatabase(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var total, snapshot, itemSum Money
	if err := db.QueryRow(`SELECT total,checkout_balance,
		(SELECT SUM(price) FROM order_items WHERE order_id=orders.id)
		FROM orders WHERE user_id=$1 AND idempotency_key='exact-cart'`, buyer).Scan(&total, &snapshot, &itemSum); err != nil || total != 30 || snapshot != 0 || itemSum != total {
		t.Fatal("migration changed order amounts")
	}
	checkout(200)
	balance(buyer, 0)
	balance(seller, 2010)
	var debit, credit Money
	if err := db.QueryRow(`SELECT SUM(amount) FILTER(WHERE kind='purchase'),SUM(amount) FILTER(WHERE kind='sale') FROM wallet_transactions`).Scan(&debit, &credit); err != nil || debit != 30 || credit != 10 {
		t.Fatal("incorrect ledger")
	}
	deposit := func(input string, status int) {
		t.Helper()
		req := authenticatedTestRequest(t, db, buyer, http.MethodPost, "/api/wallet/deposit", strings.NewReader(`{"amount":`+input+`}`))
		w := httptest.NewRecorder()
		demoDepositHandler(db)(w, req)
		if w.Code != status {
			t.Fatalf("deposit status %d, want %d", w.Code, status)
		}
	}
	exec("INSERT INTO wishlist_items(user_id,product_slug,target_price) VALUES($1,'checkout-game',0.15)", buyer)
	exec("INSERT INTO product_price_history(product_slug,price,available) VALUES('checkout-game',0.12,true)")
	list := httptest.NewRecorder()
	wishlistHandler(db)(list, authenticatedTestRequest(t, db, buyer, "GET", "/api/wishlist", nil))
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"targetPrice":"0.15"`) || !strings.Contains(list.Body.String(), `"price":"0.12"`) {
		t.Fatal("wishlist lost exact amounts")
	}
	exec("UPDATE users SET role='admin' WHERE id=$1", buyer)
	dashboard := httptest.NewRecorder()
	adminOverviewHandler(db)(dashboard, authenticatedTestRequest(t, db, buyer, "GET", "/api/admin/overview", nil))
	if dashboard.Code != 200 || !strings.Contains(dashboard.Body.String(), `"revenue":"0.30"`) || !strings.Contains(dashboard.Body.String(), `"total":"0.30"`) {
		t.Fatalf("admin revenue or order total incorrect, status %d", dashboard.Code)
	}
	deposit("5.001", 400)
	deposit("-5", 400)
	deposit(`"5.03"`, 200)
	balance(buyer, 604)
	exec("UPDATE users SET balance=99999999.99 WHERE id=$1", buyer)
	deposit("5", 409)
	balance(buyer, maxMoney)
	exec("UPDATE offers SET price=0.11 WHERE id='extra'")
	r := httptest.NewRequest("GET", "/api/products/checkout-game/price-statistics", nil)
	r.SetPathValue("slug", "checkout-game")
	w := httptest.NewRecorder()
	productPriceStatisticsHandler(db)(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"currentAverage":"0.11"`) {
		t.Fatalf("average rounding failed, status %d", w.Code)
	}
}
