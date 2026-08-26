package service_test

import (
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

func TestWithdrawnMaterialCancelsQueuedAnalysis(t *testing.T) {
	e := newIntegrationEnv(t)
	corpus := e.prepareAcceptedCorpus()
	job, err := e.analysis.Queue(e.ctx, e.principals[domain.RoleResearcher], corpus.version.ID, "keywords", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	count, err := e.analysis.WithdrawMaterial(e.ctx, e.principals[domain.RoleEthicsReviewer], corpus.material.ID, "donor revoked computational use")
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("unexpected published findings withdrawn: %d", count)
	}
	stored, err := e.store.GetJob(e.ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != domain.JobCancelled {
		t.Fatalf("withdrawn source job state = %s, want cancelled", stored.State)
	}
	_, err = e.store.ClaimJob(e.ctx, "worker-after-withdrawal", e.clock.Now().Add(time.Minute), e.clock.Now())
	if !apperr.IsCode(err, apperr.CodeNotFound) {
		t.Fatalf("withdrawn source job remained claimable: %v", err)
	}
}
