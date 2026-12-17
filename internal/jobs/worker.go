package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

type Handler func(context.Context, Job) error

type Worker struct {
	Store    *Store
	ID       string
	Lease    time.Duration
	IdleWait time.Duration
	Backoff  func(attempt int) time.Duration
	Handlers map[string]Handler
	Log      *slog.Logger
}

func (w *Worker) Run(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return nil
		}
		worked, err := w.ProcessOne(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			w.logger().Error("job processing failed", "err", err.Error(), "worker", w.ID)
		}
		if worked {
			continue
		}
		if !sleep(ctx, w.idle()) {
			return nil
		}
	}
}

func (w *Worker) ProcessOne(ctx context.Context) (bool, error) {
	job, ok, err := w.Store.Claim(ctx, w.ID, w.lease())
	if err != nil || !ok {
		return false, err
	}
	handler := w.Handlers[job.Kind]
	var handleErr error
	if handler == nil {
		handleErr = errors.New("unknown job kind")
	} else {
		handleErr = handler(context.Background(), job)
	}
	finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if handleErr != nil {
		w.logger().Info("job failed", "job_id", job.ID.String(), "kind", job.Kind, "attempts", job.Attempts)
		return true, w.Store.Fail(finishCtx, job.ID, handleErr.Error(), w.backoff(job.Attempts))
	}
	w.logger().Info("job succeeded", "job_id", job.ID.String(), "kind", job.Kind, "attempts", job.Attempts)
	return true, w.Store.Succeed(finishCtx, job.ID)
}

func Ping(context.Context, Job) error { return nil }

func FailUntil(_ context.Context, job Job) error {
	var body struct {
		SucceedOnAttempt int `json:"succeed_on_attempt"`
	}
	if len(job.Payload) > 0 {
		if err := json.Unmarshal(job.Payload, &body); err != nil {
			return err
		}
	}
	if job.Attempts < body.SucceedOnAttempt {
		return errors.New("transient")
	}
	return nil
}

func DefaultBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	shift := attempt - 1
	if shift > 8 {
		shift = 8
	}
	delay := time.Second << shift
	if delay > 5*time.Minute {
		return 5 * time.Minute
	}
	return delay
}

func (w *Worker) lease() time.Duration {
	if w.Lease <= 0 {
		return 30 * time.Second
	}
	return w.Lease
}

func (w *Worker) idle() time.Duration {
	if w.IdleWait <= 0 {
		return 250 * time.Millisecond
	}
	return w.IdleWait
}

func (w *Worker) backoff(attempt int) time.Duration {
	if w.Backoff != nil {
		return w.Backoff(attempt)
	}
	return DefaultBackoff(attempt)
}

func (w *Worker) logger() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}

func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func NewWorkerID() (string, error) {
	value, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	return "worker-" + value.String(), nil
}
