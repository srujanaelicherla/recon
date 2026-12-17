// Package jobs is a PostgreSQL-backed queue. The API inserts pending jobs
// inside the caller's tenant transaction. The worker claims with SKIP LOCKED.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/srujanaelicherla/recon/internal/platform/apperr"
	"github.com/srujanaelicherla/recon/internal/platform/id"
)

const (
	KindPing   = "ping"
	KindImport = "import_batch"
)

type Job struct {
	ID             uuid.UUID       `json:"id"`
	WorkspaceID    *uuid.UUID      `json:"workspace_id,omitempty"`
	Kind           string          `json:"kind"`
	IdempotencyKey string          `json:"idempotency_key"`
	Payload        json.RawMessage `json:"payload"`
	Status         string          `json:"status"`
	Attempts       int             `json:"attempts"`
	MaxAttempts    int             `json:"max_attempts"`
	RunAt          time.Time       `json:"run_at"`
	LastError      *string         `json:"last_error,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

type NewJob struct {
	WorkspaceID    uuid.UUID
	Kind           string
	IdempotencyKey string
	Payload        any
	MaxAttempts    int
}

func Insert(ctx context.Context, tx pgx.Tx, in NewJob) (Job, error) {
	if in.MaxAttempts == 0 {
		in.MaxAttempts = 8
	}
	payload, err := json.Marshal(in.Payload)
	if err != nil {
		return Job{}, err
	}
	jobID, err := id.New()
	if err != nil {
		return Job{}, err
	}
	var job Job
	err = tx.QueryRow(ctx, `
		INSERT INTO jobs (id, workspace_id, kind, idempotency_key, payload, status, max_attempts)
		VALUES ($1, $2, $3, $4, $5, 'pending', $6)
		ON CONFLICT (kind, idempotency_key) DO NOTHING
		RETURNING id, workspace_id, kind, idempotency_key, payload, status, attempts, max_attempts, run_at, last_error, created_at`,
		jobID, in.WorkspaceID, in.Kind, in.IdempotencyKey, payload, in.MaxAttempts,
	).Scan(scanJob(&job)...)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `
			SELECT id, workspace_id, kind, idempotency_key, payload, status, attempts, max_attempts, run_at, last_error, created_at
			FROM jobs WHERE kind = $1 AND idempotency_key = $2`, in.Kind, in.IdempotencyKey).Scan(scanJob(&job)...)
		if errors.Is(err, pgx.ErrNoRows) {
			return Job{}, apperr.New(http.StatusConflict, "idempotency_key_reused", "That idempotency key was already used.")
		}
		if err != nil {
			return Job{}, err
		}
		if job.WorkspaceID == nil || *job.WorkspaceID != in.WorkspaceID {
			return Job{}, apperr.New(http.StatusConflict, "idempotency_key_reused", "That idempotency key was already used.")
		}
		return job, nil
	}
	return job, err
}

func List(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID) ([]Job, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, workspace_id, kind, idempotency_key, payload, status, attempts, max_attempts, run_at, last_error, created_at
		FROM jobs WHERE workspace_id = $1
		ORDER BY created_at DESC
		LIMIT 50`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		var job Job
		if err := rows.Scan(scanJob(&job)...); err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	return out, rows.Err()
}

func Get(ctx context.Context, tx pgx.Tx, workspaceID, jobID uuid.UUID) (Job, error) {
	var job Job
	err := tx.QueryRow(ctx, `
		SELECT id, workspace_id, kind, idempotency_key, payload, status, attempts, max_attempts, run_at, last_error, created_at
		FROM jobs WHERE workspace_id = $1 AND id = $2`, workspaceID, jobID).Scan(scanJob(&job)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, apperr.New(http.StatusNotFound, "not_found", "We couldn't find that job.")
	}
	return job, err
}

type Store struct {
	Pool *pgxpool.Pool
}

func (s *Store) Claim(ctx context.Context, workerID string, lease time.Duration) (Job, bool, error) {
	var job Job
	err := s.Pool.QueryRow(ctx, `
		UPDATE jobs SET
			status = 'running',
			locked_by = $1,
			locked_until = now() + ($2 * interval '1 second'),
			attempts = attempts + 1
		WHERE id = (
			SELECT id FROM jobs
			WHERE (status IN ('pending', 'failed') AND run_at <= now())
			   OR (status = 'running' AND locked_until IS NOT NULL AND locked_until <= now())
			ORDER BY run_at, id
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		RETURNING id, workspace_id, kind, idempotency_key, payload, status, attempts, max_attempts, run_at, last_error, created_at`,
		workerID, lease.Seconds(),
	).Scan(scanJob(&job)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}
	return job, true, nil
}

func (s *Store) Succeed(ctx context.Context, jobID uuid.UUID) error {
	_, err := s.Pool.Exec(ctx, `
		UPDATE jobs
		SET status = 'succeeded', locked_by = NULL, locked_until = NULL, last_error = NULL
		WHERE id = $1`, jobID)
	return err
}

func (s *Store) Fail(ctx context.Context, jobID uuid.UUID, message string, backoff time.Duration) error {
	if len(message) > 500 {
		message = message[:500]
	}
	_, err := s.Pool.Exec(ctx, `
		UPDATE jobs SET
			status = CASE WHEN attempts >= max_attempts THEN 'dead' ELSE 'failed' END,
			run_at = CASE WHEN attempts >= max_attempts THEN run_at ELSE now() + ($2 * interval '1 second') END,
			locked_by = NULL,
			locked_until = NULL,
			last_error = $3
		WHERE id = $1 AND status = 'running'`, jobID, backoff.Seconds(), message)
	return err
}

func scanJob(job *Job) []any {
	return []any{
		&job.ID, &job.WorkspaceID, &job.Kind, &job.IdempotencyKey, &job.Payload,
		&job.Status, &job.Attempts, &job.MaxAttempts, &job.RunAt, &job.LastError, &job.CreatedAt,
	}
}
