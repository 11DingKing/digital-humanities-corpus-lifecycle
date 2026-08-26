package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
)

type Processor interface {
	Process(context.Context, domain.ComputeJob, func(string) error) (string, error)
}
type Runner struct {
	store           repository.Store
	clock           clock.Clock
	processor       Processor
	owner           string
	interval, lease time.Duration
	logger          *slog.Logger
}

func New(store repository.Store, c clock.Clock, p Processor, owner string, interval, lease time.Duration, logger *slog.Logger) *Runner {
	return &Runner{store: store, clock: c, processor: p, owner: owner, interval: interval, lease: lease, logger: logger}
}

func (r *Runner) Run(ctx context.Context) error {
	if _, err := r.store.RecoverExpiredJobs(ctx, r.clock.Now()); err != nil {
		return fmt.Errorf("recover jobs at worker start: %w", err)
	}
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := r.RunOnce(ctx); err != nil && !apperr.IsCode(err, apperr.CodeNotFound) {
				r.logger.Error("analysis job iteration failed", "error", err)
			}
		}
	}
}

func (r *Runner) RunOnce(ctx context.Context) error {
	now := r.clock.Now()
	job, err := r.store.ClaimJob(ctx, r.owner, now.Add(r.lease), now)
	if err != nil {
		return err
	}
	jobCtx, cancel := context.WithDeadline(ctx, now.Add(r.lease))
	defer cancel()
	checkpoint := func(value string) error {
		if err := job.SaveCheckpoint(r.owner, value, r.clock.Now()); err != nil {
			return err
		}
		return r.store.SaveJobCheckpoint(jobCtx, job, "worker-"+r.owner)
	}
	result, processErr := r.processor.Process(jobCtx, job, checkpoint)
	now = r.clock.Now()
	if processErr == nil {
		if err = job.Complete(r.owner, result, now); err != nil {
			return err
		}
		return r.store.CompleteJob(ctx, job, "worker-"+r.owner)
	}
	if errors.Is(processErr, context.Canceled) || errors.Is(processErr, context.DeadlineExceeded) {
		processErr = fmt.Errorf("analysis interrupted: %w", processErr)
		job.PrepareInterruptedRetry(now)
	}
	if err = job.Fail(r.owner, processErr, backoff(job.Attempts), now); err != nil {
		return err
	}
	persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelPersist()
	return r.store.FailJob(persistCtx, job, "worker-"+r.owner)
}

func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 6 {
		attempt = 6
	}
	return time.Duration(1<<(attempt-1)) * time.Second
}
