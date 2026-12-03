package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	jobWishlistPriceScan  = "wishlist_price_scan"
	jobOrderNotifications = "order_notifications"
	jobRefundNotification = "refund_notification"
	jobMaintenance        = "maintenance_cleanup"
)

type backgroundJob struct {
	ID             int64
	Type           string
	Payload        []byte
	Attempt        int
	MaxAttempts    int
	Priority       int
	StartedAt      time.Time
	IdempotencyKey string
}

func retryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := 5 * time.Second * time.Duration(1<<min(attempt-1, 6))
	if delay > 5*time.Minute {
		return 5 * time.Minute
	}
	return delay
}

func enqueueJobTx(ctx context.Context, tx *sql.Tx, jobType string, payload any, priority int, key string) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO background_jobs(job_type,payload,priority,idempotency_key)
		VALUES($1,$2,$3,$4) ON CONFLICT(idempotency_key) DO NOTHING`, jobType, encoded, priority, key)
	return err
}

func enqueueJob(ctx context.Context, db *sql.DB, jobType string, payload any, priority int, key string) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO background_jobs(job_type,payload,priority,idempotency_key)
		VALUES($1,$2,$3,$4) ON CONFLICT(idempotency_key) DO NOTHING`, jobType, encoded, priority, key)
	return err
}

func startBackgroundQueue(ctx context.Context, db *sql.DB) {
	host, _ := os.Hostname()
	workerID := host + ":" + strconv.Itoa(os.Getpid())
	go runBackgroundWorker(ctx, db, workerID)
	go scheduleBackgroundJobs(ctx, db)
}

func scheduleBackgroundJobs(ctx context.Context, db *sql.DB) {
	queueScheduledJobs(ctx, db, time.Now())
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			queueScheduledJobs(ctx, db, now)
		}
	}
}

func queueScheduledJobs(ctx context.Context, db *sql.DB, now time.Time) {
	slot := now.UTC().Truncate(5 * time.Minute).Format("20060102T1504")
	if err := enqueueJob(ctx, db, jobWishlistPriceScan, map[string]string{}, 0, "wishlist-price-scan:"+slot); err != nil {
		log.Printf("enqueue wishlist price scan: %v", err)
	}
	if err := enqueueJob(ctx, db, jobMaintenance, map[string]string{}, -5, "maintenance:"+now.UTC().Format("20060102")); err != nil {
		log.Printf("enqueue queue maintenance: %v", err)
	}
}

func runBackgroundWorker(ctx context.Context, db *sql.DB, workerID string) {
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := claimNextJob(ctx, db, workerID)
		if err != nil {
			log.Printf("claim background job: %v", err)
			if !waitQueue(ctx, time.Second) {
				return
			}
			continue
		}
		if job == nil {
			if !waitQueue(ctx, 300*time.Millisecond) {
				return
			}
			continue
		}
		jobCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err = processBackgroundJob(jobCtx, db, *job)
		cancel()
		if finishErr := finishBackgroundJob(context.Background(), db, *job, err, time.Since(job.StartedAt)); finishErr != nil {
			log.Printf("finish background job %d: %v", job.ID, finishErr)
		}
	}
}

func waitQueue(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func claimNextJob(ctx context.Context, db *sql.DB, workerID string) (*backgroundJob, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `WITH recovered AS (
		UPDATE background_jobs SET status=CASE WHEN attempt_count >= max_attempts THEN 'failed' ELSE 'pending' END,
		available_at=NOW(), worker_id='', locked_at=NULL, completed_at=CASE WHEN attempt_count >= max_attempts THEN NOW() ELSE NULL END,
		last_error='Worker lease expired before the job finished.'
		WHERE status='running' AND locked_at < NOW() - INTERVAL '10 minutes'
		RETURNING id,attempt_count,status
	) INSERT INTO job_execution_logs(job_id,attempt,outcome,message)
	SELECT id,attempt_count,status,'Worker lease expired.' FROM recovered`)
	if err != nil {
		return nil, err
	}
	var job backgroundJob
	err = tx.QueryRowContext(ctx, `WITH next_job AS (
		SELECT id FROM background_jobs WHERE status='pending' AND available_at <= NOW()
		ORDER BY priority DESC, available_at, created_at, id FOR UPDATE SKIP LOCKED LIMIT 1
	) UPDATE background_jobs j SET status='running', attempt_count=j.attempt_count+1, started_at=NOW(),
	locked_at=NOW(), worker_id=$1 FROM next_job n WHERE j.id=n.id
	RETURNING j.id,j.job_type,j.payload,j.attempt_count,j.max_attempts,j.priority,j.started_at,j.idempotency_key`, workerID).
		Scan(&job.ID, &job.Type, &job.Payload, &job.Attempt, &job.MaxAttempts, &job.Priority, &job.StartedAt, &job.IdempotencyKey)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &job, nil
}

func finishBackgroundJob(ctx context.Context, db *sql.DB, job backgroundJob, jobErr error, duration time.Duration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	outcome, message := "completed", "Job completed."
	if jobErr != nil {
		message = safeJobFailure(job.Type, jobErr)
		if job.Attempt < job.MaxAttempts {
			outcome = "retrying"
			_, err = tx.ExecContext(ctx, `UPDATE background_jobs SET status='pending',available_at=NOW()+($1 * INTERVAL '1 microsecond'),
				started_at=NULL,locked_at=NULL,worker_id='',last_error=$2 WHERE id=$3 AND status='running'`,
				retryDelay(job.Attempt).Microseconds(), message, job.ID)
		} else {
			outcome = "failed"
			_, err = tx.ExecContext(ctx, `UPDATE background_jobs SET status='failed',completed_at=NOW(),locked_at=NULL,worker_id='',last_error=$1 WHERE id=$2 AND status='running'`, message, job.ID)
		}
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE background_jobs SET status='completed',completed_at=NOW(),locked_at=NULL,worker_id='',last_error='' WHERE id=$1 AND status='running'`, job.ID)
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO job_execution_logs(job_id,attempt,outcome,message,duration_ms) VALUES($1,$2,$3,$4,$5)`, job.ID, job.Attempt, outcome, message, duration.Milliseconds()); err != nil {
		return err
	}
	return tx.Commit()
}

func safeJobFailure(jobType string, err error) string {
	// Keep failure details useful without storing payloads such as order or key data.
	message := strings.TrimSpace(err.Error())
	if len(message) > 400 {
		message = message[:400]
	}
	if message == "" {
		message = "unknown error"
	}
	return fmt.Sprintf("%s: %s", jobType, message)
}

func processBackgroundJob(ctx context.Context, db *sql.DB, job backgroundJob) error {
	switch job.Type {
	case jobWishlistPriceScan:
		if err := recordProductPrices(ctx, db); err != nil {
			return fmt.Errorf("price scan failed")
		}
		return nil
	case jobOrderNotifications:
		var payload struct {
			OrderID string `json:"orderId"`
		}
		if json.Unmarshal(job.Payload, &payload) != nil || payload.OrderID == "" {
			return errors.New("invalid order notification job")
		}
		return notifyOrderParties(ctx, db, payload.OrderID)
	case jobRefundNotification:
		var payload struct {
			RefundID int64 `json:"refundId"`
		}
		if json.Unmarshal(job.Payload, &payload) != nil || payload.RefundID < 1 {
			return errors.New("invalid refund notification job")
		}
		return notifyRefundCustomer(ctx, db, payload.RefundID)
	case jobMaintenance:
		return cleanupExpiredRecords(ctx, db)
	default:
		return errors.New("unsupported job type")
	}
}

func notifyOrderParties(ctx context.Context, db *sql.DB, orderID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errors.New("could not start order notification")
	}
	defer tx.Rollback()
	var buyerID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT user_id FROM orders WHERE id=$1`, orderID).Scan(&buyerID); err != nil {
		return errors.New("order for confirmation was not found")
	}
	if buyerID.Valid {
		_, err = tx.ExecContext(ctx, `INSERT INTO notifications(user_id,kind,title,message,event_key)
			VALUES($1,'order_confirmation','Purchase confirmed',$2,$3) ON CONFLICT(event_key) DO NOTHING`, buyerID.Int64, "Your order "+orderID+" is confirmed and ready in Activity.", "order:"+orderID+":buyer")
		if err != nil {
			return errors.New("could not save order confirmation")
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO notifications(user_id,kind,title,message,event_key)
		SELECT u.id,'seller_sale','You made a sale',$2||string_agg(DISTINCT oi.product_name,', '),$3||CAST(u.id AS TEXT)
		FROM order_items oi JOIN users u ON lower(u.email)=lower(oi.seller)
		WHERE oi.order_id=$1 GROUP BY u.id ON CONFLICT(event_key) DO NOTHING`, orderID, "A buyer purchased: ", "order:"+orderID+":seller:")
	if err != nil {
		return errors.New("could not save seller sale notification")
	}
	return tx.Commit()
}

func notifyRefundCustomer(ctx context.Context, db *sql.DB, refundID int64) error {
	_, err := db.ExecContext(ctx, `INSERT INTO notifications(user_id,kind,title,message,event_key)
		SELECT user_id,'refund_update','Refund update','Your refund for order '||order_id||' was '||status||'.',
		'refund:'||CAST(id AS TEXT)||':'||status FROM refund_requests WHERE id=$1 AND status IN ('approved','rejected')
		ON CONFLICT(event_key) DO NOTHING`, refundID)
	if err != nil {
		return errors.New("could not save refund notification")
	}
	return nil
}

func cleanupExpiredRecords(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < NOW()`); err != nil {
		return errors.New("could not remove expired sessions")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM background_jobs WHERE status IN ('completed','failed','cancelled') AND created_at < NOW() - INTERVAL '90 days'`); err != nil {
		return errors.New("could not remove old job records")
	}
	return nil
}
