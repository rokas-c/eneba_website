package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type lostCheckoutResponse struct{ *httptest.ResponseRecorder }

func (lostCheckoutResponse) Write([]byte) (int, error) { return 0, errors.New("connection closed") }

func TestCheckoutIdempotency(t *testing.T) {
	for _, scenario := range []string{"sequential", "concurrent", "lost response", "changed payload", "insufficient", "rollback", "last inventory", "wallet race", "user scope", "invalid key", "migration", "reversed", "multi item", "moderation"} {
		t.Run(scenario, func(t *testing.T) {
			db := accountingTestDB(t)
			cipher := testKeyCipher(t, 23)
			buyer, seller, offer := checkoutFixture(t, db, cipher)
			handler := checkoutHandler(db, cipher)
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := db.Exec(query, args...); err != nil {
					t.Fatal(err)
				}
			}
			request := func(key string) *http.Request {
				r := checkoutRequest(t, db, buyer, offer)
				r.Header.Set("Idempotency-Key", key)
				return r
			}
			send := func(r *http.Request, status int) string {
				t.Helper()
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if w.Code != status {
					t.Fatalf("status %d, want %d", w.Code, status)
				}
				return w.Body.String()
			}
			race := func(a, b *http.Request) (*httptest.ResponseRecorder, *httptest.ResponseRecorder) {
				start := make(chan struct{})
				done := make(chan *httptest.ResponseRecorder, 2)
				for _, req := range []*http.Request{a, b} {
					go func(r *http.Request) {
						<-start
						w := httptest.NewRecorder()
						handler.ServeHTTP(w, r)
						done <- w
					}(req)
				}
				close(start)
				x, y := <-done, <-done
				if x.Code != 200 {
					x, y = y, x
				}
				if x.Code != 200 {
					t.Fatalf("neither succeeded: %d %d", x.Code, y.Code)
				}
				return x, y
			}
			check := func(n int, balance Money) {
				t.Helper()
				var orders, debits, credits, sold, items, jobs int
				var buyerBalance, sellerBalance Money
				err := db.QueryRow(`SELECT (SELECT count(*) FROM orders),
 (SELECT count(*) FROM wallet_transactions WHERE kind='purchase'),
 (SELECT count(*) FROM wallet_transactions WHERE kind='sale'),
 (SELECT count(*) FROM offer_inventory WHERE sold_order_id IS NOT NULL),
 (SELECT count(*) FROM order_items),(SELECT count(*) FROM background_jobs),
 (SELECT balance FROM users WHERE id=$1),(SELECT balance FROM users WHERE id=$2)`, buyer, seller).Scan(&orders, &debits, &credits, &sold, &items, &jobs, &buyerBalance, &sellerBalance)
				if err != nil {
					t.Fatal(err)
				}
				// Selling the final key deletes the offer and cascades its inventory rows.
				expectedSold := n
				if n == 2 {
					expectedSold = 0
				}
				if orders != n || debits != n || credits != n || items != n || jobs != n || buyerBalance != balance || sellerBalance != 2000+1000*Money(n) || sold != expectedSold {
					t.Fatalf("orders=%d debits=%d credits=%d sold=%d items=%d jobs=%d balances=%v/%v", orders, debits, credits, sold, items, jobs, buyerBalance, sellerBalance)
				}
			}
			switch scenario {
			case "moderation":
				for _, status := range []string{"pending", "rejected"} {
					exec("UPDATE products SET moderation_status=$1", status)
					send(request("same"), 400)
					check(0, 5000)
					r := httptest.NewRequest("GET", "/", nil)
					r.SetPathValue("slug", "checkout-game")
					w := httptest.NewRecorder()
					productOffersHandler(db).ServeHTTP(w, r)
					if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
						t.Fatal("hidden offers listed")
					}
				}
				exec("UPDATE products SET moderation_status='approved'")
				send(request("same"), 200)
			case "migration":
				exec("ALTER TABLE orders DROP COLUMN idempotency_key, DROP COLUMN checkout_hash, DROP COLUMN checkout_balance")
				exec("INSERT INTO orders(id,user_id,email,total,currency) SELECT 'old-'||n,id,email,10,'EUR' FROM users CROSS JOIN generate_series(1,2) n WHERE id=$1", buyer)
				for i := 0; i < 2; i++ {
					if err := migrateDatabase(context.Background(), db); err != nil {
						t.Fatal(err)
					}
				}
				var old int
				if err := db.QueryRow("SELECT count(*) FROM orders WHERE idempotency_key IS NULL").Scan(&old); err != nil || old != 2 {
					t.Fatal("legacy orders not preserved")
				}
				send(request("same"), 200)
				return
			case "reversed":
				send(request("same"), 200)
				exec("UPDATE orders SET order_status='cancelled'")
				send(request("same"), 409)
			case "multi item":
				exec("UPDATE offers SET price=0.10")
				multi := func() *http.Request {
					r := request("same")
					line := `{"productSlug":"checkout-game","offerId":"checkout-seller-offer"}`
					r.Body = io.NopCloser(strings.NewReader(`{"items":[` + line + "," + line + `],"acknowledgePlatformRegion":true}`))
					return r
				}
				first := send(multi(), 200)
				var receipt Order
				if json.Unmarshal([]byte(first), &receipt) != nil || len(receipt.Items) != 2 || receipt.Items[0].Key == receipt.Items[1].Key || receipt.Total != 20 || send(multi(), 200) != first {
					t.Fatal("multi-item replay failed")
				}
				return
			case "sequential":
				first := send(request("same"), 200)
				if send(request("same"), 200) != first {
					t.Fatal("receipt changed")
				}
			case "concurrent":
				a, b := race(request("same"), request("same"))
				if b.Code != 200 || a.Body.String() != b.Body.String() {
					t.Fatalf("duplicate response differs: %d", b.Code)
				}
			case "lost response":
				handler.ServeHTTP(lostCheckoutResponse{httptest.NewRecorder()}, request("same"))
				check(1, 4000)
				exec("UPDATE users SET balance=45 WHERE id=$1", buyer)
				var receipt Order
				if json.Unmarshal([]byte(send(request("same"), 200)), &receipt) != nil || receipt.Balance != 4000 || len(receipt.Items) != 1 {
					t.Fatal("lost original receipt")
				}
				var id string
				if err := db.QueryRow("SELECT id FROM orders").Scan(&id); err != nil || receipt.OrderID != id {
					t.Fatal("wrong replayed order")
				}
				check(1, 4500)
				return
			case "changed payload":
				send(request("same"), 200)

				changed := checkoutRequest(t, db, buyer, "other")
				changed.Header.Set("Idempotency-Key", "same")
				send(changed, 409)
			case "insufficient":
				exec("UPDATE users SET balance=9 WHERE id=$1", buyer)
				send(request("same"), 402)
				check(0, 900)
				exec("UPDATE users SET balance=50 WHERE id=$1", buyer)
				send(request("same"), 200)
			case "rollback":
				// Fail after wallet updates, inventory allocation and item insertion.
				exec("ALTER TABLE background_jobs ADD CONSTRAINT force_failure CHECK (false)")
				send(request("same"), 500)
				check(0, 5000)
				exec("ALTER TABLE background_jobs DROP CONSTRAINT force_failure")
				send(request("same"), 200)
			case "last inventory", "user scope":
				var other int64
				if err := db.QueryRow(`INSERT INTO users(email,password_hash,balance) SELECT 'other@test.invalid',password_hash,50 FROM users WHERE id=$1 RETURNING id`, buyer).Scan(&other); err != nil {
					t.Fatal(err)
				}
				second := checkoutRequest(t, db, other, offer)
				if scenario == "last inventory" {
					exec("DELETE FROM offer_inventory WHERE id=(SELECT max(id) FROM offer_inventory)")
					a, b := race(request("first"), second)
					if b.Code != 400 && b.Code != 409 {
						t.Fatalf("unexpected second status %d", b.Code)
					}
					var count, debits, allocations int
					var combinedBalance Money
					if err := db.QueryRow(`SELECT (SELECT count(*) FROM orders),
 (SELECT count(*) FROM wallet_transactions WHERE kind='purchase'),
 (SELECT count(*) FROM order_items),
 (SELECT sum(balance) FROM users WHERE id IN ($1,$2))`, buyer, other).Scan(&count, &debits, &allocations, &combinedBalance); err != nil || count != 1 || debits != 1 || allocations != 1 || combinedBalance != 9000 {
						t.Fatal("expected one allocation and debit")
					}
					var receipt Order
					if json.Unmarshal(a.Body.Bytes(), &receipt) != nil {
						t.Fatal("invalid receipt")
					}
					retry := request("first")
					if receipt.Email == "other@test.invalid" {
						retry = checkoutRequest(t, db, other, offer)
					}
					if send(retry, 200) != a.Body.String() {
						t.Fatal("sold out replay changed")
					}
					return
				}
				a, b := race(request("checkout-test"), second)
				var firstOrder, secondOrder Order
				if b.Code != 200 || json.Unmarshal(a.Body.Bytes(), &firstOrder) != nil || json.Unmarshal(b.Body.Bytes(), &secondOrder) != nil || firstOrder.OrderID == secondOrder.OrderID || firstOrder.Email == secondOrder.Email || len(firstOrder.Items) != 1 || len(secondOrder.Items) != 1 || firstOrder.Items[0].Key == secondOrder.Items[0].Key {
					t.Fatal("key was not user scoped")
				}
				check(2, 4000)
				return
			case "wallet race":
				exec("UPDATE users SET balance=10 WHERE id=$1", buyer)
				// Independent offers avoid serializing the requests on a shared offer lock.
				exec(`INSERT INTO offers(id,product_slug,seller,price,currency,region,delivery,seller_id) SELECT 'second',product_slug,'second seller',price,currency,region,delivery,seller_id FROM offers WHERE id=$1`, offer)
				exec(`INSERT INTO offer_inventory(offer_id,key_code,key_encrypted) SELECT 'second',key_code,key_encrypted FROM offer_inventory`)
				_, b := race(request("first"), checkoutRequest(t, db, buyer, "second"))
				if b.Code != 402 {
					t.Fatalf("wallet race status %d", b.Code)
				}
				check(1, 0)
				return
			case "invalid key":
				for _, key := range []string{"", "has space", strings.Repeat("x", 129)} {
					send(request(key), 400)
				}
				r := request("valid")
				r.Body = io.NopCloser(strings.NewReader("{}{}"))
				send(r, 400)
				check(0, 5000)
				return
			}
			check(1, 4000)
		})
	}
}

func TestSchemaRollback(t *testing.T) {
	db := accountingTestDB(t)
	original := schemaSQL
	defer func() { schemaSQL = original }()
	schemaSQL = "CREATE TABLE migration_probe(id int); SELECT 1/0;"
	if migrateDatabase(context.Background(), db) == nil {
		t.Fatal("expected error")
	}
	var clean bool
	if err := db.QueryRow("SELECT to_regclass('migration_probe') IS NULL").Scan(&clean); err != nil || !clean {
		t.Fatal("partial schema persisted")
	}
}
