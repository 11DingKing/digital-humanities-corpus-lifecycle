package worker_test

import (
	"context"
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/worker"
)

type checkpointThenBlockProcessor struct{ saved chan struct{} }

func (p *checkpointThenBlockProcessor) Process(ctx context.Context, job domain.ComputeJob, checkpoint func(string) error) (string, error) {
	if err := checkpoint("segment"); err != nil {
		return "", err
	}
	close(p.saved)
	<-ctx.Done()
	return "", ctx.Err()
}

func TestInterruptedWorkerPreservesResumeCheckpoint(t *testing.T) {
	e := newWorkerEnv(t)
	processor := &checkpointThenBlockProcessor{saved: make(chan struct{})}
	runner := worker.New(e.store, e.clock, processor, "worker-interrupted", time.Millisecond, time.Minute, logger())
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan error, 1)
	go func() { done <- runner.RunOnce(ctx) }()
	<-processor.saved
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("persist interrupted retry: %v", err)
	}
	stored, err := e.store.GetJob(e.ctx, e.job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != domain.JobRetryWait {
		t.Fatalf("interrupted job state = %s, want retry_wait", stored.State)
	}
	if stored.Checkpoint != "segment" {
		t.Fatalf("resume checkpoint lost after interruption: %q", stored.Checkpoint)
	}
}
