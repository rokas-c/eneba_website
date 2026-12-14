package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type adminJob struct {
	ID           int64      `json:"id"`
	Type         string     `json:"type"`
	Status       string     `json:"status"`
	Priority     int        `json:"priority"`
	AttemptCount int        `json:"attemptCount"`
	MaxAttempts  int        `json:"maxAttempts"`
	CreatedAt    time.Time  `json:"createdAt"`
	StartedAt    *time.Time `json:"startedAt"`
	CompletedAt  *time.Time `json:"completedAt"`
	LastError    string     `json:"lastError"`
}

func readAdminJob(rows *sql.Rows) (adminJob, error) {
	var job adminJob
	var startedAt, completedAt sql.NullTime
	err := rows.Scan(&job.ID, &job.Type, &job.Status, &job.Priority, &job.AttemptCount, &job.MaxAttempts,
		&job.CreatedAt, &startedAt, &completedAt, &job.LastError)
	if startedAt.Valid {
		job.StartedAt = &startedAt.Time
	}
	if completedAt.Valid {
		job.CompletedAt = &completedAt.Time
	}
	return job, err
}

func adminJobsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		limit, offset, q := pageParams(r)
		status, jobType := r.URL.Query().Get("status"), strings.TrimSpace(r.URL.Query().Get("type"))
		if status != "" && status != "pending" && status != "running" && status != "completed" && status != "failed" && status != "cancelled" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid job status"})
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT id,job_type,status,priority,attempt_count,max_attempts,created_at,started_at,completed_at,CASE WHEN last_error='' THEN '' ELSE 'Job failed.' END
			FROM background_jobs WHERE ($1='' OR job_type ILIKE '%'||$1||'%') AND ($2='' OR status=$2)
			AND ($3='' OR job_type ILIKE '%'||$3||'%')
			ORDER BY created_at DESC,id DESC LIMIT $4 OFFSET $5`, jobType, status, q, limit, offset)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load jobs"})
			return
		}
		defer rows.Close()
		jobs := make([]adminJob, 0)
		for rows.Next() {
			job, err := readAdminJob(rows)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load jobs"})
				return
			}
			jobs = append(jobs, job)
		}
		if rows.Err() != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load jobs"})
			return
		}
		writeJSON(w, http.StatusOK, jobs)
	}
}

func adminJobStatisticsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		var processed, pending, running, failed int64
		var averageMs float64
		err := db.QueryRowContext(r.Context(), `SELECT COUNT(*) FILTER(WHERE status='completed'),COUNT(*) FILTER(WHERE status='pending'),
			COUNT(*) FILTER(WHERE status='running'),COUNT(*) FILTER(WHERE status='failed'),
			COALESCE(AVG(EXTRACT(EPOCH FROM (completed_at-started_at))*1000) FILTER(WHERE status='completed'),0)
			FROM background_jobs`).Scan(&processed, &pending, &running, &failed, &averageMs)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load job statistics"})
			return
		}
		rows, err := db.QueryContext(r.Context(), `SELECT id,job_type,completed_at,COALESCE(EXTRACT(EPOCH FROM (completed_at-started_at))*1000,0)
			FROM background_jobs WHERE status='completed' ORDER BY completed_at DESC LIMIT 5`)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load recent jobs"})
			return
		}
		defer rows.Close()
		recent := make([]map[string]any, 0, 5)
		for rows.Next() {
			var id int64
			var jobType string
			var completed time.Time
			var duration float64
			if err := rows.Scan(&id, &jobType, &completed, &duration); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load recent jobs"})
				return
			}
			recent = append(recent, map[string]any{"id": id, "type": jobType, "completedAt": completed, "durationMs": duration})
		}
		if rows.Err() != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load recent jobs"})
			return
		}
		stats := map[string]any{"processed": processed, "pending": pending, "running": running, "failed": failed, "averageProcessingMs": averageMs, "recentCompleted": recent}
		writeJSON(w, http.StatusOK, stats)
	}
}

func adminJobDetailsHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid job id"})
			return
		}
		var job adminJob
		var startedAt, completedAt sql.NullTime
		err = db.QueryRowContext(r.Context(), `SELECT id,job_type,status,priority,attempt_count,max_attempts,created_at,started_at,completed_at,CASE WHEN last_error='' THEN '' ELSE 'Job failed.' END
			FROM background_jobs WHERE id=$1`, id).Scan(&job.ID, &job.Type, &job.Status, &job.Priority, &job.AttemptCount, &job.MaxAttempts, &job.CreatedAt, &startedAt, &completedAt, &job.LastError)
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "job not found"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load job details"})
			return
		}
		if startedAt.Valid {
			job.StartedAt = &startedAt.Time
		}
		if completedAt.Valid {
			job.CompletedAt = &completedAt.Time
		}
		rows, err := db.QueryContext(r.Context(), `SELECT attempt,outcome,CASE WHEN message IN ('Job completed.', 'Admin requested a retry.', 'Admin cancelled the pending job.', 'Worker lease expired.') THEN message ELSE 'Job failed.' END,duration_ms,created_at FROM job_execution_logs WHERE job_id=$1 ORDER BY created_at DESC,id DESC`, id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load job history"})
			return
		}
		defer rows.Close()
		history := make([]map[string]any, 0)
		for rows.Next() {
			var attempt int
			var outcome, message string
			var duration int64
			var created time.Time
			if err := rows.Scan(&attempt, &outcome, &message, &duration, &created); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load job history"})
				return
			}
			history = append(history, map[string]any{"attempt": attempt, "outcome": outcome, "message": message, "durationMs": duration, "createdAt": created})
		}
		writeJSON(w, http.StatusOK, map[string]any{"job": job, "history": history})
	}
}

func retryAdminJobHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid job id"})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not retry job"})
			return
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(r.Context(), `UPDATE background_jobs SET status='pending',attempt_count=0,available_at=NOW(),started_at=NULL,completed_at=NULL,locked_at=NULL,worker_id='',last_error='' WHERE id=$1 AND status='failed'`, id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not retry job"})
			return
		}
		changed, _ := result.RowsAffected()
		if changed == 0 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "only failed jobs can be retried"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO job_execution_logs(job_id,attempt,outcome,message) VALUES($1,0,'manual_retry','Admin requested a retry.')`, id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not record job retry"})
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not retry job"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "pending"})
	}
}

func cancelAdminJobHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, db); !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id < 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid job id"})
			return
		}
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not cancel job"})
			return
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(r.Context(), `UPDATE background_jobs SET status='cancelled',completed_at=NOW() WHERE id=$1 AND status='pending'`, id)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not cancel job"})
			return
		}
		changed, _ := result.RowsAffected()
		if changed == 0 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "only pending jobs can be cancelled"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO job_execution_logs(job_id,attempt,outcome,message) VALUES($1,0,'cancelled','Admin cancelled the pending job.')`, id); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not record job cancellation"})
			return
		}
		if err := tx.Commit(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not cancel job"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
	}
}
