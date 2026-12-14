package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testKeyCipher(t *testing.T, fill byte) *keyCipher {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = fill
	}
	cipher, err := newKeyCipher(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	return cipher
}

func TestKeyCipherRejectsMissingAndInvalidSecrets(t *testing.T) {
	for name, secret := range map[string]string{
		"missing":        "",
		"invalid base64": "not-base64!",
		"wrong length":   base64.StdEncoding.EncodeToString(make([]byte, 31)),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := newKeyCipher(secret); err == nil {
				t.Fatal("expected invalid key encryption secret to be rejected")
			}
		})
	}
}

func TestKeyCipherAuthenticatesCiphertext(t *testing.T) {
	cipher := testKeyCipher(t, 7)
	stored, err := cipher.encrypt("REAL-GAME-KEY")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "REAL-GAME-KEY") {
		t.Fatal("ciphertext contains plaintext key")
	}
	plaintext, err := cipher.decrypt(stored, true)
	if err != nil || plaintext != "REAL-GAME-KEY" {
		t.Fatalf("decrypt returned %q, %v", plaintext, err)
	}
	if _, err := testKeyCipher(t, 8).decrypt(stored, true); err == nil {
		t.Fatal("expected a different secret to fail authentication")
	}
	if _, err := cipher.decrypt(stored, false); err == nil {
		t.Fatal("expected plaintext records to be rejected by the retrieval path")
	}
}

func TestOrderKeyMigrationOwnershipAndAPIExposure(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, sellerID, _, _ := accountingFixture(t, db, 1000)
	var otherBuyerID int64
	if err := db.QueryRow(`INSERT INTO users(email,password_hash) VALUES('other@test.invalid','hash') RETURNING id`).Scan(&otherBuyerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE offers SET key_code='LEGACY-OFFER-KEY' WHERE id='test-offer'`); err != nil {
		t.Fatal(err)
	}
	if err := migrateDatabase(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	cipher := testKeyCipher(t, 9)
	if err := migrateLegacyOfferKeys(context.Background(), db, cipher); err != nil {
		t.Fatal(err)
	}
	var importedInventory int
	if err := db.QueryRow(`SELECT COUNT(*) FROM offer_inventory WHERE offer_id='test-offer'`).Scan(&importedInventory); err != nil {
		t.Fatal(err)
	}
	if importedInventory != 2 {
		t.Fatalf("expected existing and migrated inventory keys, got %d", importedInventory)
	}
	if err := migrateLegacyOfferKeys(context.Background(), db, cipher); err != nil {
		t.Fatalf("second legacy-key migration should be safe and idempotent: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM offer_inventory WHERE offer_id='test-offer'`); got != importedInventory {
		t.Fatalf("second legacy-key migration duplicated inventory: got %d, want %d", got, importedInventory)
	}
	if err := migrateStoredKeys(context.Background(), db, cipher); err != nil {
		t.Fatal(err)
	}
	var legacyOfferKey string
	if err := db.QueryRow(`SELECT key_code FROM offers WHERE id='test-offer'`).Scan(&legacyOfferKey); err != nil {
		t.Fatal(err)
	}
	if legacyOfferKey != "" {
		t.Fatal("legacy offer key was not moved out of the plaintext offers column")
	}
	var unencryptedInventory, unencryptedOrders int
	if err := db.QueryRow(`SELECT COUNT(*) FROM offer_inventory WHERE key_encrypted=FALSE`).Scan(&unencryptedInventory); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM order_items WHERE key_encrypted=FALSE`).Scan(&unencryptedOrders); err != nil {
		t.Fatal(err)
	}
	if unencryptedInventory != 0 || unencryptedOrders != 0 {
		t.Fatalf("legacy data remained plaintext: inventory=%d orderItems=%d", unencryptedInventory, unencryptedOrders)
	}
	inventoryRows, err := db.Query(`SELECT key_code,key_encrypted FROM offer_inventory WHERE offer_id='test-offer'`)
	if err != nil {
		t.Fatal(err)
	}
	preservedKeys := make(map[string]bool)
	for inventoryRows.Next() {
		var stored string
		var encrypted bool
		if err := inventoryRows.Scan(&stored, &encrypted); err != nil {
			inventoryRows.Close()
			t.Fatal(err)
		}
		key, err := cipher.decrypt(stored, encrypted)
		if err != nil {
			inventoryRows.Close()
			t.Fatal(err)
		}
		preservedKeys[key] = true
	}
	if err := inventoryRows.Err(); err != nil {
		inventoryRows.Close()
		t.Fatal(err)
	}
	if err := inventoryRows.Close(); err != nil {
		t.Fatal(err)
	}
	if !preservedKeys["TEST-KEY"] || !preservedKeys["LEGACY-OFFER-KEY"] || len(preservedKeys) != 2 {
		t.Fatalf("migration did not preserve existing and imported keys: %#v", preservedKeys)
	}
	var storedOrderKey string
	if err := db.QueryRow(`SELECT demo_key FROM order_items WHERE order_id='EN-ACCOUNTING-TEST'`).Scan(&storedOrderKey); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedOrderKey, "TEST-KEY") {
		t.Fatal("purchased key remains plaintext in the database")
	}
	if err := migrateStoredKeys(context.Background(), db, cipher); err != nil {
		t.Fatalf("second migration should be safe and idempotent: %v", err)
	}
	var storedOrderKeyAfter string
	if err := db.QueryRow(`SELECT demo_key FROM order_items WHERE order_id='EN-ACCOUNTING-TEST'`).Scan(&storedOrderKeyAfter); err != nil || storedOrderKeyAfter != storedOrderKey {
		t.Fatalf("second migration changed ciphertext: %v", err)
	}
	if err := migrateStoredKeys(context.Background(), db, testKeyCipher(t, 10)); err == nil {
		t.Fatal("wrong encryption secret should fail startup migration")
	}
	var stillStored string
	if err := db.QueryRow(`SELECT demo_key FROM order_items WHERE order_id='EN-ACCOUNTING-TEST'`).Scan(&stillStored); err != nil || stillStored != storedOrderKey {
		t.Fatalf("failed migration altered existing ciphertext: %v", err)
	}

	ordersMux := http.NewServeMux()
	ordersMux.HandleFunc("GET /api/account/orders/{id}", accountOrderHandler(db, cipher))
	ownerResponse := httptest.NewRecorder()
	ordersMux.ServeHTTP(ownerResponse, authenticatedTestRequest(t, db, buyerID, http.MethodGet, "/api/account/orders/EN-ACCOUNTING-TEST", nil))
	if ownerResponse.Code != http.StatusOK || !strings.Contains(ownerResponse.Body.String(), "TEST-KEY") {
		t.Fatalf("owner did not retrieve migrated purchased key: status=%d body=%s", ownerResponse.Code, ownerResponse.Body.String())
	}
	wrongBuyerResponse := httptest.NewRecorder()
	ordersMux.ServeHTTP(wrongBuyerResponse, authenticatedTestRequest(t, db, otherBuyerID, http.MethodGet, "/api/account/orders/EN-ACCOUNTING-TEST", nil))
	if wrongBuyerResponse.Code != http.StatusNotFound || strings.Contains(wrongBuyerResponse.Body.String(), "TEST-KEY") {
		t.Fatalf("different buyer could access the order key: status=%d body=%s", wrongBuyerResponse.Code, wrongBuyerResponse.Body.String())
	}
	unauthenticatedResponse := httptest.NewRecorder()
	ordersMux.ServeHTTP(unauthenticatedResponse, httptest.NewRequest(http.MethodGet, "/api/account/orders/EN-ACCOUNTING-TEST", nil))
	if unauthenticatedResponse.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthenticated request to be rejected, got %d", unauthenticatedResponse.Code)
	}

	product, err := loadProduct(context.Background(), db, "test-game")
	if err != nil {
		t.Fatal(err)
	}
	publicJSON, err := json.Marshal(product)
	if err != nil {
		t.Fatal(err)
	}
	assertNoKeyMaterial(t, string(publicJSON), "TEST-KEY", "LEGACY-OFFER-KEY", storedOrderKey)
	products, err := loadProducts(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	productListJSON, err := json.Marshal(products)
	if err != nil {
		t.Fatal(err)
	}
	assertNoKeyMaterial(t, string(productListJSON), "TEST-KEY", "LEGACY-OFFER-KEY", storedOrderKey)
	offerMux := http.NewServeMux()
	offerMux.HandleFunc("GET /api/products/{slug}/offers", productOffersHandler(db))
	offerResponse := httptest.NewRecorder()
	offerMux.ServeHTTP(offerResponse, httptest.NewRequest(http.MethodGet, "/api/products/test-game/offers", nil))
	assertNoKeyMaterial(t, offerResponse.Body.String(), "TEST-KEY", "LEGACY-OFFER-KEY", storedOrderKey)
	suggestionsMux := http.NewServeMux()
	suggestionsMux.HandleFunc("GET /api/search/suggestions", searchSuggestionsHandler(db))
	suggestionsResponse := httptest.NewRecorder()
	suggestionsMux.ServeHTTP(suggestionsResponse, httptest.NewRequest(http.MethodGet, "/api/search/suggestions?q=test", nil))
	if suggestionsResponse.Code != http.StatusOK {
		t.Fatalf("search suggestions returned %d: %s", suggestionsResponse.Code, suggestionsResponse.Body.String())
	}
	assertNoKeyMaterial(t, suggestionsResponse.Body.String(), "TEST-KEY", "LEGACY-OFFER-KEY", storedOrderKey)

	for name, handler := range map[string]http.Handler{
		"seller listings": sellerListingsHandler(db),
		"seller sales":    sellerSalesHandler(db),
		"buyer activity":  accountActivityHandler(db),
	} {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			userID := buyerID
			if strings.HasPrefix(name, "seller") {
				userID = sellerID
			}
			handler.ServeHTTP(recorder, authenticatedTestRequest(t, db, userID, http.MethodGet, "/", nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("endpoint returned %d: %s", recorder.Code, recorder.Body.String())
			}
			assertNoKeyMaterial(t, recorder.Body.String(), "TEST-KEY", "LEGACY-OFFER-KEY", storedOrderKey)
		})
	}
}

func TestLegacyOfferKeyMigrationRollsBackOnFailureAndCanRetry(t *testing.T) {
	db := accountingTestDB(t)
	accountingFixture(t, db, 1000)
	if _, err := db.Exec(`UPDATE offers SET key_code='LEGACY-ROLLBACK-KEY' WHERE id='test-offer'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE FUNCTION reject_legacy_key_clear() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF OLD.key_code <> '' AND NEW.key_code = '' THEN RAISE EXCEPTION 'forced migration failure'; END IF;
			RETURN NEW;
		END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_legacy_key_clear BEFORE UPDATE OF key_code ON offers FOR EACH ROW EXECUTE FUNCTION reject_legacy_key_clear()`); err != nil {
		t.Fatal(err)
	}
	cipher := testKeyCipher(t, 12)
	if err := migrateLegacyOfferKeys(context.Background(), db, cipher); err == nil {
		t.Fatal("expected the forced clear failure to abort the legacy-key migration")
	}
	var legacyValue string
	if err := db.QueryRow(`SELECT key_code FROM offers WHERE id='test-offer'`).Scan(&legacyValue); err != nil {
		t.Fatal(err)
	}
	if legacyValue != "LEGACY-ROLLBACK-KEY" {
		t.Fatalf("failed migration cleared the legacy value: %q", legacyValue)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM offer_inventory WHERE offer_id='test-offer'`); got != 1 {
		t.Fatalf("failed migration did not roll back imported inventory: got %d rows", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version=1`); got != 0 {
		t.Fatalf("failed migration left its version marked applied: %d rows", got)
	}
	if _, err := db.Exec(`DROP TRIGGER reject_legacy_key_clear ON offers`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP FUNCTION reject_legacy_key_clear()`); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyOfferKeys(context.Background(), db, cipher); err != nil {
		t.Fatalf("migration retry failed: %v", err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM offer_inventory WHERE offer_id='test-offer'`); got != 2 {
		t.Fatalf("successful retry did not import the missing key exactly once: got %d rows", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version=1`); got != 1 {
		t.Fatalf("successful retry did not record exactly one migration version: %d rows", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM offer_inventory WHERE offer_id='test-offer' AND key_encrypted=TRUE`); got != 1 {
		t.Fatalf("migrated key was not stored encrypted: %d rows", got)
	}
}

func TestLegacyOfferKeyMigrationSkipsPreviouslyImportedKey(t *testing.T) {
	db := accountingTestDB(t)
	accountingFixture(t, db, 1000)
	cipher := testKeyCipher(t, 13)
	if _, err := db.Exec(`UPDATE offers SET key_code='ALREADY-IMPORTED-KEY' WHERE id='test-offer'`); err != nil {
		t.Fatal(err)
	}
	stored, err := cipher.encrypt("ALREADY-IMPORTED-KEY")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO offer_inventory(offer_id,key_code,key_encrypted) VALUES('test-offer',$1,TRUE)`, stored); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyOfferKeys(context.Background(), db, cipher); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM offer_inventory WHERE offer_id='test-offer'`); got != 2 {
		t.Fatalf("legacy migration duplicated an already-imported key: got %d inventory rows", got)
	}
	var legacyValue string
	if err := db.QueryRow(`SELECT key_code FROM offers WHERE id='test-offer'`).Scan(&legacyValue); err != nil {
		t.Fatal(err)
	}
	if legacyValue != "" {
		t.Fatalf("legacy field was not cleared after recognizing the existing import: %q", legacyValue)
	}
}

func TestFreshDatabaseStartupKeyMigrations(t *testing.T) {
	db := accountingTestDB(t)
	cipher := testKeyCipher(t, 14)
	if err := migrateLegacyOfferKeys(context.Background(), db, cipher); err != nil {
		t.Fatal(err)
	}
	if err := migrateStoredKeys(context.Background(), db, cipher); err != nil {
		t.Fatal(err)
	}
	if err := seedProducts(context.Background(), db, sampleProducts); err != nil {
		t.Fatal(err)
	}
	if err := seedHomepage(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version=1`); got != 1 {
		t.Fatalf("fresh startup did not record the migration: %d rows", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM products`); got != len(sampleProducts) {
		t.Fatalf("fresh startup seeded %d products, want %d", got, len(sampleProducts))
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM homepage_blocks`); got != 4 {
		t.Fatalf("fresh startup seeded %d homepage blocks, want 4", got)
	}
}

func TestCreateSellerListingEncryptsKeysAndDoesNotReturnThem(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, sellerID, _, _ := accountingFixture(t, db, 1000)
	cipher := testKeyCipher(t, 11)
	request := authenticatedTestRequest(t, db, sellerID, http.MethodPost, "/api/seller/listings", strings.NewReader(`{"productSlug":"test-game","region":"EU","price":12,"keyCodes":"NEW-SECRET-KEY"}`))
	recorder := httptest.NewRecorder()
	createSellerListingHandler(db, cipher).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("could not create seller listing: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	assertNoKeyMaterial(t, recorder.Body.String(), "NEW-SECRET-KEY")
	var listing sellerListing
	if err := json.Unmarshal(recorder.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	var stored string
	var encrypted bool
	if err := db.QueryRow(`SELECT key_code,key_encrypted FROM offer_inventory WHERE offer_id=$1`, listing.ID).Scan(&stored, &encrypted); err != nil {
		t.Fatal(err)
	}
	if !encrypted || strings.Contains(stored, "NEW-SECRET-KEY") {
		t.Fatal("new seller inventory key was not encrypted at rest")
	}
	plaintext, err := cipher.decrypt(stored, encrypted)
	if err != nil || plaintext != "NEW-SECRET-KEY" {
		t.Fatalf("could not decrypt newly stored seller key: %v", err)
	}
	if _, err := db.Exec(`UPDATE users SET balance=100 WHERE id=$1`, buyerID); err != nil {
		t.Fatal(err)
	}
	checkoutBody := strings.NewReader(`{"items":[{"productSlug":"test-game","offerId":"` + listing.ID + `"}],"acknowledgePlatformRegion":true}`)
	checkoutRequest := authenticatedTestRequest(t, db, buyerID, http.MethodPost, "/api/checkout", checkoutBody)
	checkoutRequest.Header.Set("Idempotency-Key", "storage-test")
	checkoutResponse := httptest.NewRecorder()
	checkoutHandler(db, cipher).ServeHTTP(checkoutResponse, checkoutRequest)
	if checkoutResponse.Code != http.StatusOK {
		t.Fatalf("checkout failed: status=%d body=%s", checkoutResponse.Code, checkoutResponse.Body.String())
	}
	var purchased Order
	if err := json.Unmarshal(checkoutResponse.Body.Bytes(), &purchased); err != nil {
		t.Fatal(err)
	}
	if len(purchased.Items) != 1 || purchased.Items[0].Key != "NEW-SECRET-KEY" {
		t.Fatalf("authenticated checkout did not return the purchased key: %+v", purchased.Items)
	}
	var storedOrderKey string
	var orderKeyEncrypted bool
	if err := db.QueryRow(`SELECT demo_key,key_encrypted FROM order_items WHERE order_id=$1`, purchased.OrderID).Scan(&storedOrderKey, &orderKeyEncrypted); err != nil {
		t.Fatal(err)
	}
	if !orderKeyEncrypted || strings.Contains(storedOrderKey, "NEW-SECRET-KEY") {
		t.Fatal("checkout stored the delivered key as plaintext")
	}
	orderMux := http.NewServeMux()
	orderMux.HandleFunc("GET /api/account/orders/{id}", accountOrderHandler(db, cipher))
	orderResponse := httptest.NewRecorder()
	orderPath := "/api/account/orders/" + purchased.OrderID
	orderMux.ServeHTTP(orderResponse, authenticatedTestRequest(t, db, buyerID, http.MethodGet, orderPath, nil))
	if orderResponse.Code != http.StatusOK || !strings.Contains(orderResponse.Body.String(), "NEW-SECRET-KEY") {
		t.Fatalf("buyer could not retrieve the key after checkout: status=%d body=%s", orderResponse.Code, orderResponse.Body.String())
	}
}

func authenticatedTestRequest(t *testing.T, db *sql.DB, userID int64, method, path string, body io.Reader) *http.Request {
	t.Helper()
	initialRequest := httptest.NewRequest(method, path, nil)
	response := httptest.NewRecorder()
	if err := startSession(response, initialRequest, db, userID); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(method, path, body)
	request.AddCookie(response.Result().Cookies()[0])
	return request
}

func assertNoKeyMaterial(t *testing.T, response string, keyMaterial ...string) {
	t.Helper()
	for _, value := range keyMaterial {
		if value != "" && strings.Contains(response, value) {
			t.Fatalf("response unexpectedly contains key material %q", value)
		}
	}
}
