package worker_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/service"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/storage/sqlite"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/worker"
)

type workerEnv struct {
	ctx   context.Context
	store *sqlite.Store
	clock *clock.Manual
	job   domain.ComputeJob
}

func newWorkerEnv(t *testing.T) *workerEnv {
	t.Helper()
	ctx := service.WithRequestID(context.Background(), "worker-test")
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "worker.db"))
	if err != nil {
		t.Fatal(err)
	}
	c := clock.NewManual(time.Date(2026, 8, 26, 14, 0, 0, 0, time.UTC))
	identity := service.NewIdentity(store, c, time.Hour)
	register := func(email string, role domain.Role) domain.User {
		u, err := identity.Register(ctx, email, string(role), "correct-horse-battery", role)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	arch := register("archive@worker.test", domain.RoleArchivist)
	research := register("research@worker.test", domain.RoleResearcher)
	annotator := register("annotator@worker.test", domain.RoleAnnotator)
	ethics := register("ethics@worker.test", domain.RoleEthicsReviewer)
	archP := domain.Principal{UserID: arch.ID, Role: arch.Role}
	researchP := domain.Principal{UserID: research.ID, Role: research.Role}
	annotatorP := domain.Principal{UserID: annotator.ID, Role: annotator.Role}
	ethicsP := domain.Principal{UserID: ethics.ID, Role: ethics.Role}
	collections := service.NewCollection(store, c)
	annotations := service.NewAnnotation(store, c)
	analysis := service.NewAnalysis(store, c, 3)
	b, err := collections.CreateBatch(ctx, archP, "WORKER", "Worker Corpus", "Levant", 2, c.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err = collections.OpenBatch(ctx, archP, b.ID, b.Version); err != nil {
		t.Fatal(err)
	}
	m, _, err := collections.ImportMaterial(ctx, archP, b.ID, "s", "Text", "urn:text", "sum", "ar")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = collections.GrantRights(ctx, archP, m.ID, "all", "Archive", c.Now().Add(-time.Hour), c.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	v, err := collections.CreateVersion(ctx, researchP, m.ID, 1, "a corpus text", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = collections.FreezeVersion(ctx, researchP, v.ID); err != nil {
		t.Fatal(err)
	}
	a, err := annotations.Assign(ctx, researchP, v.ID, annotator.ID, "motif", c.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err = annotations.Submit(ctx, annotatorP, a.ID, a.LockVersion, []service.AnnotationInput{{Start: 0, End: 1, Label: "motif", Value: "memory"}}); err != nil {
		t.Fatal(err)
	}
	a, err = store.GetAssignment(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = annotations.Review(ctx, ethicsP, a.ID, a.LockVersion, "accept", "verified"); err != nil {
		t.Fatal(err)
	}
	job, err := analysis.Queue(ctx, researchP, v.ID, "topic-model", `{"topics":2}`)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return &workerEnv{ctx: ctx, store: store, clock: c, job: job}
}

type recordingProcessor struct {
	checkpoints []string
	result      string
	err         error
}

func (p *recordingProcessor) Process(ctx context.Context, job domain.ComputeJob, checkpoint func(string) error) (string, error) {
	for _, value := range p.checkpoints {
		if err := checkpoint(value); err != nil {
			return "", err
		}
	}
	return p.result, p.err
}
func logger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestRunnerCompletesClaimedJobAndPersistsCheckpoints(t *testing.T) {
	e := newWorkerEnv(t)
	processor := &recordingProcessor{checkpoints: []string{"tokenize", "normalize", "aggregate"}, result: `{"topics":["memory"]}`}
	runner := worker.New(e.store, e.clock, processor, "worker-a", time.Millisecond, time.Minute, logger())
	if err := runner.RunOnce(e.ctx); err != nil {
		t.Fatal(err)
	}
	job, err := e.store.GetJob(e.ctx, e.job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.State != domain.JobSucceeded || job.ResultJSON == nil || *job.ResultJSON != processor.result {
		t.Fatalf("unexpected completed job %+v", job)
	}
	if job.Checkpoint != "aggregate" {
		t.Fatalf("last checkpoint not persisted: %q", job.Checkpoint)
	}
	if job.Attempts != 1 || job.LeaseOwner != nil || job.LeaseUntil != nil {
		t.Fatalf("lease not released %+v", job)
	}
}

func TestRunnerFailureSchedulesRetryWithoutLosingCheckpoint(t *testing.T) {
	e := newWorkerEnv(t)
	processor := &recordingProcessor{checkpoints: []string{"tokenize"}, err: errors.New("temporary model failure")}
	runner := worker.New(e.store, e.clock, processor, "worker-a", time.Millisecond, time.Minute, logger())
	if err := runner.RunOnce(e.ctx); err != nil {
		t.Fatal(err)
	}
	job, err := e.store.GetJob(e.ctx, e.job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.State != domain.JobRetryWait || job.LastError == nil || *job.LastError != "temporary model failure" {
		t.Fatalf("unexpected retry job %+v", job)
	}
	if job.Checkpoint != "tokenize" {
		t.Fatalf("checkpoint lost: %q", job.Checkpoint)
	}
	if !job.NextAttemptAt.After(e.clock.Now()) {
		t.Fatalf("retry backoff absent: %s", job.NextAttemptAt)
	}
}

type blockingProcessor struct{ started chan struct{} }

func (p *blockingProcessor) Process(ctx context.Context, job domain.ComputeJob, checkpoint func(string) error) (string, error) {
	close(p.started)
	<-ctx.Done()
	return "", ctx.Err()
}
func TestRunnerPropagatesCancellationAndLeavesRecoverableRetry(t *testing.T) {
	e := newWorkerEnv(t)
	processor := &blockingProcessor{started: make(chan struct{})}
	runner := worker.New(e.store, e.clock, processor, "worker-a", time.Millisecond, time.Minute, logger())
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan error, 1)
	go func() { done <- runner.RunOnce(ctx) }()
	<-processor.started
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("runner should persist cancellation as a job failure: %v", err)
	}
	job, err := e.store.GetJob(e.ctx, e.job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.State != domain.JobRetryWait || job.LastError == nil {
		t.Fatalf("cancelled job is not retryable %+v", job)
	}
	if !stringsContains(*job.LastError, "context canceled") {
		t.Fatalf("cancellation cause not preserved: %q", *job.LastError)
	}
}

func TestLiteraryProcessorResumesAfterExistingCheckpoint(t *testing.T) {
	processor := worker.LiteraryProcessor{}
	seen := []string{}
	job := domain.ComputeJob{Algorithm: "topic-model", ParametersJSON: `{"topics":4}`, Checkpoint: "normalize"}
	result, err := processor.Process(context.Background(), job, func(value string) error { seen = append(seen, value); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != "segment" || seen[1] != "aggregate" {
		t.Fatalf("processor did not resume: %v", seen)
	}
	if !stringsContains(result, "completed_steps") || !stringsContains(result, "topic-model") {
		t.Fatalf("unexpected result %s", result)
	}
}

func TestLiteraryProcessorStopsWhenCheckpointPersistenceFails(t *testing.T) {
	processor := worker.LiteraryProcessor{}
	sentinel := errors.New("database unavailable")
	_, err := processor.Process(context.Background(), domain.ComputeJob{Algorithm: "keywords", ParametersJSON: `{}`}, func(string) error { return sentinel })
	if !errors.Is(err, sentinel) {
		t.Fatalf("checkpoint error lost: %v", err)
	}
}

func TestLiteraryProcessorHonorsPreCancelledContext(t *testing.T) {
	processor := worker.LiteraryProcessor{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	_, err := processor.Process(ctx, domain.ComputeJob{Algorithm: "keywords", ParametersJSON: `{}`}, func(string) error { called = true; return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want cancellation, got %v", err)
	}
	if called {
		t.Fatal("processor checkpointed after cancellation")
	}
}

func stringsContains(value, fragment string) bool {
	if fragment == "" {
		return true
	}
	for i := 0; i+len(fragment) <= len(value); i++ {
		if value[i:i+len(fragment)] == fragment {
			return true
		}
	}
	return false
}
