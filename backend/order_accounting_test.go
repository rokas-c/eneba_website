package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func accountingTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a dedicated PostgreSQL database to run accounting integration tests")
	}
	adminConfig, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("test database setup failed")
	}
	adminDB := stdlib.OpenDB(*adminConfig)
	if err := adminDB.Ping(); err != nil {
		adminDB.Close()
		t.Fatal("test database setup failed")
	}
	var databaseName string
	if err := adminDB.QueryRow(`SELECT current_database()`).Scan(&databaseName); err != nil {
		adminDB.Close()
		t.Fatal("test database setup failed")
	}
	if !strings.Contains(strings.ToLower(databaseName), "test") {
		adminDB.Close()
		t.Fatal("refusing to use a database without test in its name")
	}
	schema := fmt.Sprintf("accounting_test_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec(`CREATE SCHEMA ` + schema); err != nil {
		adminDB.Close()
		t.Fatal("test database setup failed")
	}
	t.Cleanup(func() {
		_, _ = adminDB.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		_ = adminDB.Close()
	})

	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("test database setup failed")
	}
	config.RuntimeParams["search_path"] = schema + ",public"
	db := stdlib.OpenDB(*config)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrateDatabase(context.Background(), db); err != nil {
		t.Fatal("test database setup failed")
	}
	return db
}

func accountingFixture(t *testing.T, db *sql.DB, sellerBalance Money) (buyerID, sellerID, adminID, refundID int64) {
	t.Helper()
	ctx := context.Background()
	if err := db.QueryRowContext(ctx, `INSERT INTO users(email,password_hash,balance) VALUES('buyer@test.invalid','hash',3) RETURNING id`).Scan(&buyerID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(email,password_hash,role,balance) VALUES('seller@test.invalid','hash','key_seller',$1) RETURNING id`, sellerBalance).Scan(&sellerID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO users(email,password_hash,role) VALUES('admin@test.invalid','hash','admin') RETURNING id`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO products(slug,name,category,platform,region,price,currency,cover,description) VALUES('test-game','Test Game','Games','PC','Global',10,'EUR','violet','test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO offers(id,product_slug,seller,price,currency,region,delivery,seller_id) VALUES('test-offer','test-game','seller@test.invalid',10,'EUR','Global','Instant', $1)`, sellerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO orders(id,user_id,email,total,currency) VALUES('EN-ACCOUNTING-TEST',$1,'buyer@test.invalid',10,'EUR')`, buyerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO offer_inventory(offer_id,key_code,sold_order_id) VALUES('test-offer','TEST-KEY','EN-ACCOUNTING-TEST')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO order_items(order_id,product_slug,product_name,platform,seller,region,price,currency,demo_key) VALUES('EN-ACCOUNTING-TEST','test-game','Test Game','PC','seller@test.invalid','Global',10,'EUR','TEST-KEY')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO wallet_transactions(user_id,kind,amount,order_id) VALUES($1,'purchase',10,'EN-ACCOUNTING-TEST'),($2,'sale',10,'EN-ACCOUNTING-TEST')`, buyerID, sellerID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO refund_requests(order_id,user_id,reason) VALUES('EN-ACCOUNTING-TEST',$1,'test reason') RETURNING id`, buyerID).Scan(&refundID); err != nil {
		t.Fatal(err)
	}
	return buyerID, sellerID, adminID, refundID
}

func TestApproveRefundReversesWalletAndOrderAtomically(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, sellerID, adminID, refundID := accountingFixture(t, db, 1000)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decideRefundTx(context.Background(), tx, refundID, adminID, "approved", "approved in test"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	assertAccountingState(t, db, buyerID, sellerID, 1300, 0, "refunded", "approved", 1, 1)
	var soldOrder sql.NullString
	if err := db.QueryRow(`SELECT sold_order_id FROM offer_inventory WHERE offer_id='test-offer'`).Scan(&soldOrder); err != nil || !soldOrder.Valid {
		t.Fatalf("delivered key should remain consumed: soldOrder=%v err=%v", soldOrder, err)
	}
}

func TestRefundWithInsufficientSellerBalanceRollsBack(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, sellerID, adminID, refundID := accountingFixture(t, db, 200)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	err = func() error {
		_, err := decideRefundTx(context.Background(), tx, refundID, adminID, "approved", "")
		return err
	}()
	if !errors.Is(err, errSellerInsufficientFunds) {
		t.Fatalf("expected insufficient seller balance, got %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertAccountingState(t, db, buyerID, sellerID, 300, 200, "completed", "pending", 0, 0)
}

func TestRefundCannotBeProcessedTwice(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, sellerID, adminID, refundID := accountingFixture(t, db, 1000)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decideRefundTx(context.Background(), tx, refundID, adminID, "approved", ""); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	tx, err = db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	_, err = decideRefundTx(context.Background(), tx, refundID, adminID, "approved", "")
	if !errors.Is(err, errRefundAlreadyResolved) {
		t.Fatalf("expected already-resolved error, got %v", err)
	}
	_ = tx.Rollback()
	assertAccountingState(t, db, buyerID, sellerID, 1300, 0, "refunded", "approved", 1, 1)
}

func TestDuplicateRefundRequestIsRejected(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, _, _, _ := accountingFixture(t, db, 1000)
	_, err := db.Exec(`INSERT INTO refund_requests(order_id,user_id,reason) VALUES('EN-ACCOUNTING-TEST',$1,'duplicate')`, buyerID)
	if err == nil {
		t.Fatal("expected the unique order and buyer constraint to reject a duplicate refund request")
	}
}

func TestRejectingRefundDoesNotChangeWalletOrOrder(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, sellerID, adminID, refundID := accountingFixture(t, db, 1000)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decideRefundTx(context.Background(), tx, refundID, adminID, "rejected", "not eligible"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	assertAccountingState(t, db, buyerID, sellerID, 300, 1000, "completed", "rejected", 0, 0)
}

func TestCancellationWithInsufficientSellerBalanceRollsBack(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, sellerID, _, _ := accountingFixture(t, db, 200)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	err = reverseCompletedOrder(context.Background(), tx, "EN-ACCOUNTING-TEST", buyerID, "cancelled")
	if !errors.Is(err, errSellerInsufficientFunds) {
		t.Fatalf("expected insufficient seller balance, got %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertAccountingState(t, db, buyerID, sellerID, 300, 200, "completed", "pending", 0, 0)
}

func TestCancellationReversesFundsRejectsPendingRefundAndIsOneTime(t *testing.T) {
	db := accountingTestDB(t)
	buyerID, sellerID, _, refundID := accountingFixture(t, db, 1000)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := reverseCompletedOrder(context.Background(), tx, "EN-ACCOUNTING-TEST", buyerID, "cancelled"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE refund_requests SET status='rejected',admin_note='Order cancelled by admin' WHERE id=$1 AND status='pending'`, refundID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	tx, err = db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	err = reverseCompletedOrder(context.Background(), tx, "EN-ACCOUNTING-TEST", buyerID, "cancelled")
	if !errors.Is(err, errOrderNotReversible) {
		t.Fatalf("expected repeated cancellation to be rejected, got %v", err)
	}
	_ = tx.Rollback()
	assertAccountingState(t, db, buyerID, sellerID, 1300, 0, "cancelled", "rejected", 1, 1)
}

func assertAccountingState(t *testing.T, db *sql.DB, buyerID, sellerID int64, buyerBalance, sellerBalance Money, orderStatus, refundStatus string, refunds, reversals int) {
	t.Helper()
	var gotBuyer, gotSeller Money
	if err := db.QueryRow(`SELECT balance FROM users WHERE id=$1`, buyerID).Scan(&gotBuyer); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT balance FROM users WHERE id=$1`, sellerID).Scan(&gotSeller); err != nil {
		t.Fatal(err)
	}
	var gotOrder, gotRefund string
	if err := db.QueryRow(`SELECT order_status FROM orders WHERE id='EN-ACCOUNTING-TEST'`).Scan(&gotOrder); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT status FROM refund_requests WHERE order_id='EN-ACCOUNTING-TEST'`).Scan(&gotRefund); err != nil {
		t.Fatal(err)
	}
	var gotRefunds, gotReversals int
	if err := db.QueryRow(`SELECT COUNT(*) FILTER(WHERE kind='refund'),COUNT(*) FILTER(WHERE kind='sale_reversal') FROM wallet_transactions WHERE order_id='EN-ACCOUNTING-TEST'`).Scan(&gotRefunds, &gotReversals); err != nil {
		t.Fatal(err)
	}
	if gotBuyer != buyerBalance || gotSeller != sellerBalance || gotOrder != orderStatus || gotRefund != refundStatus || gotRefunds != refunds || gotReversals != reversals {
		t.Fatalf("unexpected accounting state: buyer=%v seller=%v order=%s refund=%s refunds=%d reversals=%d", gotBuyer, gotSeller, gotOrder, gotRefund, gotRefunds, gotReversals)
	}
}
