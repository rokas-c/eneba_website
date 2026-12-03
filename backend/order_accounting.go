package main

import (
	"context"
	"database/sql"
	"errors"
)

var (
	errOrderNotReversible      = errors.New("order is not eligible for reversal")
	errSellerInsufficientFunds = errors.New("seller balance is insufficient to reverse proceeds")
	errRefundAlreadyResolved   = errors.New("refund request is already resolved")
)

// reverseCompletedOrder reverses the demo wallet entries and moves a completed
// order to a terminal state in the caller's transaction. Delivered digital keys
// are deliberately not returned to inventory because they may already be used.
func reverseCompletedOrder(ctx context.Context, tx *sql.Tx, orderID string, expectedBuyerID int64, status string) error {
	if status != "cancelled" && status != "refunded" {
		return errOrderNotReversible
	}
	var buyerID sql.NullInt64
	var total float64
	var orderStatus string
	err := tx.QueryRowContext(ctx, `SELECT user_id,total,order_status FROM orders WHERE id=$1 FOR UPDATE`, orderID).
		Scan(&buyerID, &total, &orderStatus)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (!buyerID.Valid || buyerID.Int64 != expectedBuyerID || orderStatus != "completed")) {
		return errOrderNotReversible
	}
	if err != nil {
		return err
	}

	type sellerPayout struct {
		userID int64
		amount float64
	}
	rows, err := tx.QueryContext(ctx, `SELECT user_id,SUM(amount) FROM wallet_transactions
		WHERE order_id=$1 AND kind='sale' GROUP BY user_id ORDER BY user_id`, orderID)
	if err != nil {
		return err
	}
	sellers := make([]sellerPayout, 0)
	for rows.Next() {
		var seller sellerPayout
		if err := rows.Scan(&seller.userID, &seller.amount); err != nil {
			rows.Close()
			return err
		}
		sellers = append(sellers, seller)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, seller := range sellers {
		var balance float64
		err := tx.QueryRowContext(ctx, `UPDATE users SET balance=balance-$1 WHERE id=$2 AND balance >= $1 RETURNING balance`, seller.amount, seller.userID).Scan(&balance)
		if errors.Is(err, sql.ErrNoRows) {
			return errSellerInsufficientFunds
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO wallet_transactions (user_id,kind,amount,order_id) VALUES ($1,'sale_reversal',$2,$3)`, seller.userID, seller.amount, orderID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET balance=balance+$1 WHERE id=$2`, total, buyerID.Int64); err != nil {
		return err
	}
	if total > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO wallet_transactions (user_id,kind,amount,order_id) VALUES ($1,'refund',$2,$3)`, buyerID.Int64, total, orderID); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE orders SET order_status=$1,payment_status='demo_refunded' WHERE id=$2 AND order_status='completed'`, status, orderID)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		if err != nil {
			return err
		}
		return errOrderNotReversible
	}
	return nil
}

func decideRefundTx(ctx context.Context, tx *sql.Tx, refundID, adminID int64, status, note string) (string, error) {
	if status != "approved" && status != "rejected" {
		return "", errRefundAlreadyResolved
	}
	var buyerID int64
	var orderID string
	err := tx.QueryRowContext(ctx, `SELECT user_id,order_id FROM refund_requests WHERE id=$1 AND status='pending'`, refundID).
		Scan(&buyerID, &orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errRefundAlreadyResolved
	}
	if err != nil {
		return "", err
	}
	if status == "approved" {
		if err := reverseCompletedOrder(ctx, tx, orderID, buyerID, "refunded"); err != nil {
			return "", err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE refund_requests SET status=$1,admin_note=$2,resolved_by=$3,updated_at=NOW() WHERE id=$4 AND status='pending'`, status, note, adminID, refundID)
	if err != nil {
		return "", err
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		if err != nil {
			return "", err
		}
		return "", errRefundAlreadyResolved
	}
	return orderID, nil
}
