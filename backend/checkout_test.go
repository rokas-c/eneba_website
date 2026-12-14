package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func checkoutFixture(t *testing.T, db *sql.DB, cipher *keyCipher) (buyerID, sellerID int64, offerID string) {
	t.Helper()
	if err := db.QueryRow(`INSERT INTO users(email,password_hash,balance) VALUES('checkout-buyer@test.invalid','hash',50) RETURNING id`).Scan(&buyerID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO users(email,password_hash,role,balance) VALUES('checkout-seller@test.invalid','hash','key_seller',20) RETURNING id`).Scan(&sellerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO products(slug,name,category,platform,region,price,currency,cover,description) VALUES('checkout-game','Checkout Game','Games','PC','Global',10,'EUR','violet','test')`); err != nil {
		t.Fatal(err)
	}
	offerID = "checkout-seller-offer"
	if _, err := db.Exec(`INSERT INTO offers(id,product_slug,seller,price,currency,region,delivery,seller_id) VALUES($1,'checkout-game','checkout-seller@test.invalid',10,'EUR','Global','Instant',$2)`, offerID, sellerID); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"CHECKOUT-KEY-1", "CHECKOUT-KEY-2"} {
		stored, err := cipher.encrypt(key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO offer_inventory(offer_id,key_code,key_encrypted) VALUES($1,$2,TRUE)`, offerID, stored); err != nil {
			t.Fatal(err)
		}
	}
	return buyerID, sellerID, offerID
}

func checkoutRequest(t *testing.T, db *sql.DB, userID int64, offerID string) *http.Request {
	t.Helper()
	body := `{"items":[{"productSlug":"checkout-game","offerId":"` + offerID + `"}],"acknowledgePlatformRegion":true}`
	r := authenticatedTestRequest(t, db, userID, http.MethodPost, "/api/checkout", strings.NewReader(body))
	r.Header.Set("Idempotency-Key", "checkout-test")
	return r
}

func TestCheckoutRejectsSelfPurchaseWithoutChangingState(t *testing.T) {
	db := accountingTestDB(t)
	cipher := testKeyCipher(t, 21)
	_, sellerID, offerID := checkoutFixture(t, db, cipher)

	recorder := httptest.NewRecorder()
	checkoutHandler(db, cipher).ServeHTTP(recorder, checkoutRequest(t, db, sellerID, offerID))
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected self-purchase rejection, got %d: %s", recorder.Code, recorder.Body.String())
	}

	var balance Money
	if err := db.QueryRow(`SELECT balance FROM users WHERE id=$1`, sellerID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 2000 {
		t.Fatalf("self-purchase changed seller/buyer balance to %v", balance)
	}
	var orders, sales, available, sold int
	if err := db.QueryRow(`SELECT COUNT(*) FROM orders`).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM wallet_transactions WHERE user_id=$1 AND kind='sale'`, sellerID).Scan(&sales); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FILTER(WHERE sold_order_id IS NULL), COUNT(*) FILTER(WHERE sold_order_id IS NOT NULL) FROM offer_inventory WHERE offer_id=$1`, offerID).Scan(&available, &sold); err != nil {
		t.Fatal(err)
	}
	if orders != 0 || sales != 0 || available != 2 || sold != 0 {
		t.Fatalf("self-purchase changed marketplace state: orders=%d sales=%d available=%d sold=%d", orders, sales, available, sold)
	}
}

func TestCheckoutAllowsBuyerToPurchaseAnotherSellersOffer(t *testing.T) {
	db := accountingTestDB(t)
	cipher := testKeyCipher(t, 22)
	buyerID, sellerID, offerID := checkoutFixture(t, db, cipher)

	recorder := httptest.NewRecorder()
	checkoutHandler(db, cipher).ServeHTTP(recorder, checkoutRequest(t, db, buyerID, offerID))
	if recorder.Code != http.StatusOK {
		t.Fatalf("normal buyer checkout failed: %d: %s", recorder.Code, recorder.Body.String())
	}
	var order Order
	if err := json.Unmarshal(recorder.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	if len(order.Items) != 1 || order.Items[0].Key != "CHECKOUT-KEY-1" {
		t.Fatalf("checkout returned unexpected purchased items: %+v", order.Items)
	}
	var buyerBalance, sellerBalance Money
	if err := db.QueryRow(`SELECT balance FROM users WHERE id=$1`, buyerID).Scan(&buyerBalance); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT balance FROM users WHERE id=$1`, sellerID).Scan(&sellerBalance); err != nil {
		t.Fatal(err)
	}
	var orders, sales, available, sold int
	if err := db.QueryRow(`SELECT COUNT(*) FROM orders WHERE id=$1 AND user_id=$2`, order.OrderID, buyerID).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM wallet_transactions WHERE user_id=$1 AND kind='sale' AND order_id=$2`, sellerID, order.OrderID).Scan(&sales); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FILTER(WHERE sold_order_id IS NULL), COUNT(*) FILTER(WHERE sold_order_id IS NOT NULL) FROM offer_inventory WHERE offer_id=$1`, offerID).Scan(&available, &sold); err != nil {
		t.Fatal(err)
	}
	if buyerBalance != 4000 || sellerBalance != 3000 || orders != 1 || sales != 1 || available != 1 || sold != 1 {
		t.Fatalf("unexpected successful checkout state: buyer=%v seller=%v orders=%d sales=%d available=%d sold=%d", buyerBalance, sellerBalance, orders, sales, available, sold)
	}
}
