package service_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/service"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/storage/sqlite"
)

type integrationEnv struct {
	t           *testing.T
	ctx         context.Context
	path        string
	store       *sqlite.Store
	clock       *clock.Manual
	identity    *service.IdentityService
	collections *service.CollectionService
	annotations *service.AnnotationService
	analysis    *service.AnalysisService
	users       map[domain.Role]domain.User
	principals  map[domain.Role]domain.Principal
}

func newIntegrationEnv(t *testing.T) *integrationEnv {
	t.Helper()
	ctx := service.WithRequestID(context.Background(), "test-request")
	path := filepath.Join(t.TempDir(), "corpus.db")
	store, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	c := clock.NewManual(time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC))
	e := &integrationEnv{t: t, ctx: ctx, path: path, store: store, clock: c, identity: service.NewIdentity(store, c, 2*time.Hour), collections: service.NewCollection(store, c), annotations: service.NewAnnotation(store, c), analysis: service.NewAnalysis(store, c, 3), users: map[domain.Role]domain.User{}, principals: map[domain.Role]domain.Principal{}}
	accounts := []struct {
		role  domain.Role
		email string
	}{{domain.RoleArchivist, "archive@test.local"}, {domain.RoleResearcher, "research@test.local"}, {domain.RoleAnnotator, "annotator@test.local"}, {domain.RoleEthicsReviewer, "ethics@test.local"}}
	for _, account := range accounts {
		u, err := e.identity.Register(ctx, account.email, string(account.role), "correct-horse-battery", account.role)
		if err != nil {
			t.Fatal(err)
		}
		e.users[account.role] = u
		e.principals[account.role] = domain.Principal{UserID: u.ID, Email: u.Email, Role: u.Role, SessionID: u.ID}
	}
	t.Cleanup(func() { _ = store.Close() })
	return e
}

type preparedCorpus struct {
	batch      domain.CollectionBatch
	material   domain.Material
	version    domain.TextVersion
	assignment domain.Assignment
}

func (e *integrationEnv) prepareAcceptedCorpus() preparedCorpus {
	e.t.Helper()
	arch := e.principals[domain.RoleArchivist]
	research := e.principals[domain.RoleResearcher]
	annotator := e.principals[domain.RoleAnnotator]
	ethics := e.principals[domain.RoleEthicsReviewer]
	b, err := e.collections.CreateBatch(e.ctx, arch, "B-2026", "Balkan Field Letters", "Balkans", 4, e.clock.Now().Add(30*24*time.Hour))
	if err != nil {
		e.t.Fatal(err)
	}
	if err = e.collections.OpenBatch(e.ctx, arch, b.ID, b.Version); err != nil {
		e.t.Fatal(err)
	}
	b, err = e.collections.GetBatch(e.ctx, arch, b.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	m, replayed, err := e.collections.ImportMaterial(e.ctx, arch, b.ID, "archive-001", "Letter from Sofia", "urn:archive:sofia:1", "checksum-a", "bg")
	if err != nil || replayed {
		e.t.Fatalf("import material replayed=%v err=%v", replayed, err)
	}
	_, err = e.collections.GrantRights(e.ctx, arch, m.ID, "all", "Regional Archive", e.clock.Now().Add(-time.Hour), e.clock.Now().Add(20*24*time.Hour))
	if err != nil {
		e.t.Fatal(err)
	}
	v, err := e.collections.CreateVersion(e.ctx, research, m.ID, 1, "A translated letter with literary motifs.", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	if err = e.collections.FreezeVersion(e.ctx, research, v.ID); err != nil {
		e.t.Fatal(err)
	}
	v, err = e.store.GetVersion(e.ctx, v.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	a, err := e.annotations.Assign(e.ctx, research, v.ID, annotator.UserID, "motif", e.clock.Now().Add(48*time.Hour))
	if err != nil {
		e.t.Fatal(err)
	}
	items := []service.AnnotationInput{{Start: 0, End: 10, Label: "place", Value: "Sofia"}, {Start: 12, End: 20, Label: "motif", Value: "exile"}}
	if err = e.annotations.Submit(e.ctx, annotator, a.ID, a.LockVersion, items); err != nil {
		e.t.Fatal(err)
	}
	a, err = e.store.GetAssignment(e.ctx, a.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	if err = e.annotations.Review(e.ctx, ethics, a.ID, a.LockVersion, "accept", "Spans match the licensed source."); err != nil {
		e.t.Fatal(err)
	}
	a, err = e.store.GetAssignment(e.ctx, a.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return preparedCorpus{batch: b, material: m, version: v, assignment: a}
}

func TestIdentityLoginLogoutAndExpiry(t *testing.T) {
	e := newIntegrationEnv(t)
	result, err := e.identity.Login(e.ctx, " RESEARCH@test.local ", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if result.Token == "" || !result.ExpiresAt.Equal(e.clock.Now().Add(2*time.Hour)) {
		t.Fatalf("unexpected login %+v", result)
	}
	if result.User.PasswordHash != "" {
		t.Fatal("password hash leaked")
	}
	p, err := e.identity.Authenticate(e.ctx, result.Token)
	if err != nil {
		t.Fatal(err)
	}
	if p.Role != domain.RoleResearcher || p.UserID != result.User.ID {
		t.Fatalf("unexpected principal %+v", p)
	}
	if err = e.identity.Logout(e.ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err = e.identity.Authenticate(e.ctx, result.Token); !apperr.IsCode(err, apperr.CodeUnauthenticated) {
		t.Fatalf("revoked token accepted: %v", err)
	}
	second, err := e.identity.Login(e.ctx, "research@test.local", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(2 * time.Hour)
	if _, err = e.identity.Authenticate(e.ctx, second.Token); !apperr.IsCode(err, apperr.CodeUnauthenticated) {
		t.Fatalf("expired token accepted: %v", err)
	}
}

func TestIdentityRejectsInvalidCredentialsAndWeakRegistration(t *testing.T) {
	e := newIntegrationEnv(t)
	cases := []struct{ name, email, password string }{{"unknown", "nobody@test.local", "correct-horse-battery"}, {"wrong password", "research@test.local", "not-the-password"}, {"blank password", "research@test.local", ""}}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := e.identity.Login(e.ctx, tt.email, tt.password)
			if !apperr.IsCode(err, apperr.CodeUnauthenticated) {
				t.Fatalf("want unauthenticated, got %v", err)
			}
		})
	}
	if _, err := e.identity.Register(e.ctx, "new@test.local", "New", "short", domain.RoleResearcher); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatalf("weak password accepted: %v", err)
	}
	if _, err := e.identity.Register(e.ctx, "research@test.local", "Duplicate", "correct-horse-battery", domain.RoleResearcher); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("duplicate email accepted: %v", err)
	}
}

func TestCollectionLifecyclePersistsAuditAndVersions(t *testing.T) {
	e := newIntegrationEnv(t)
	c := e.prepareAcceptedCorpus()
	if c.batch.Status != domain.BatchOpen {
		t.Fatalf("unexpected batch status %s", c.batch.Status)
	}
	if c.version.Status != domain.VersionFrozen {
		t.Fatalf("unexpected version status %s", c.version.Status)
	}
	if c.assignment.Status != domain.AssignmentAccepted {
		t.Fatalf("unexpected assignment status %s", c.assignment.Status)
	}
	events, err := e.store.ListAudit(e.ctx, "annotation_assignment", c.assignment.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) < 3 {
		t.Fatalf("expected assignment create, submit and review audits, got %d", len(events))
	}
	for _, event := range events {
		if event.RequestID != "test-request" || event.Result != "success" {
			t.Fatalf("invalid audit event %+v", event)
		}
	}
	material, err := e.store.GetMaterial(e.ctx, c.material.ID)
	if err != nil {
		t.Fatal(err)
	}
	if material.SourceURI != "urn:archive:sofia:1" || material.Status != domain.MaterialActive {
		t.Fatalf("unexpected material %+v", material)
	}
}

func TestMaterialImportIsIdempotentForSameSourceAndChecksum(t *testing.T) {
	e := newIntegrationEnv(t)
	arch := e.principals[domain.RoleArchivist]
	b, err := e.collections.CreateBatch(e.ctx, arch, "IDEM", "Idempotent Import", "Caucasus", 2, e.clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.collections.OpenBatch(e.ctx, arch, b.ID, b.Version); err != nil {
		t.Fatal(err)
	}
	first, replayed, err := e.collections.ImportMaterial(e.ctx, arch, b.ID, "src", "Diary", "urn:diary", "same-sum", "ka")
	if err != nil || replayed {
		t.Fatalf("first import replayed=%v err=%v", replayed, err)
	}
	second, replayed, err := e.collections.ImportMaterial(e.ctx, arch, b.ID, "src", "Different title ignored", "urn:changed", "same-sum", "ka")
	if err != nil || !replayed {
		t.Fatalf("second import replayed=%v err=%v", replayed, err)
	}
	if first.ID != second.ID || second.Title != "Diary" {
		t.Fatalf("replay changed stored record first=%+v second=%+v", first, second)
	}
	if _, _, err = e.collections.ImportMaterial(e.ctx, arch, b.ID, "src", "Diary", "urn:diary", "different-sum", "ka"); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("conflicting import accepted: %v", err)
	}
	events, err := e.store.ListAudit(e.ctx, "material", first.ID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("replay should not duplicate audit, got %d", len(events))
	}
}

func TestMaterialsRequireOpenBatchAndAuthorizedRole(t *testing.T) {
	e := newIntegrationEnv(t)
	arch := e.principals[domain.RoleArchivist]
	b, err := e.collections.CreateBatch(e.ctx, arch, "DRAFT", "Draft", "Levant", 1, e.clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = e.collections.ImportMaterial(e.ctx, arch, b.ID, "src", "Title", "urn:x", "sum", "ar"); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("draft import accepted: %v", err)
	}
	if _, err = e.collections.CreateBatch(e.ctx, e.principals[domain.RoleAnnotator], "X", "X", "X", 1, e.clock.Now().Add(time.Hour)); !apperr.IsCode(err, apperr.CodeForbidden) {
		t.Fatalf("annotator created batch: %v", err)
	}
	if err = e.collections.OpenBatch(e.ctx, e.principals[domain.RoleResearcher], b.ID, b.Version); !apperr.IsCode(err, apperr.CodeForbidden) {
		t.Fatalf("researcher opened batch: %v", err)
	}
}

func TestOptimisticBatchTransitionRejectsStaleVersion(t *testing.T) {
	e := newIntegrationEnv(t)
	arch := e.principals[domain.RoleArchivist]
	b, err := e.collections.CreateBatch(e.ctx, arch, "VERSION", "Versioned", "Maghreb", 1, e.clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.collections.OpenBatch(e.ctx, arch, b.ID, b.Version); err != nil {
		t.Fatal(err)
	}
	if err = e.collections.SealBatch(e.ctx, arch, b.ID, b.Version); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("stale transition accepted: %v", err)
	}
	updated, err := e.collections.GetBatch(e.ctx, arch, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != domain.BatchOpen || updated.Version != 2 {
		t.Fatalf("stale transition altered batch %+v", updated)
	}
}

func TestRightsExpiryBlocksVersionCreation(t *testing.T) {
	e := newIntegrationEnv(t)
	arch := e.principals[domain.RoleArchivist]
	research := e.principals[domain.RoleResearcher]
	b, err := e.collections.CreateBatch(e.ctx, arch, "RIGHTS", "Rights", "Andes", 2, e.clock.Now().Add(10*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	_ = e.collections.OpenBatch(e.ctx, arch, b.ID, b.Version)
	m, _, err := e.collections.ImportMaterial(e.ctx, arch, b.ID, "s", "Notebook", "urn:n", "sum", "es")
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.collections.GrantRights(e.ctx, arch, m.ID, "research", "Donor", e.clock.Now().Add(-time.Hour), e.clock.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(time.Minute)
	if _, err = e.collections.CreateVersion(e.ctx, research, m.ID, 1, "content", nil); !apperr.IsCode(err, apperr.CodeForbidden) {
		t.Fatalf("expired rights accepted: %v", err)
	}
}

func TestAnnotationSubmissionRollsBackOnDuplicateSpan(t *testing.T) {
	e := newIntegrationEnv(t)
	c := e.prepareAcceptedCorpus()
	research := e.principals[domain.RoleResearcher]
	annotator := e.principals[domain.RoleAnnotator]
	a, err := e.annotations.Assign(e.ctx, research, c.version.ID, annotator.UserID, "sentiment", e.clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	duplicate := []service.AnnotationInput{{Start: 1, End: 3, Label: "tone", Value: "sad"}, {Start: 1, End: 3, Label: "tone", Value: "sad"}}
	err = e.annotations.Submit(e.ctx, annotator, a.ID, a.LockVersion, duplicate)
	if err == nil {
		t.Fatal("duplicate annotation submission unexpectedly committed")
	}
	stored, err := e.store.GetAssignment(e.ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != domain.AssignmentAssigned || stored.LockVersion != 1 {
		t.Fatalf("failed transaction changed assignment %+v", stored)
	}
	valid := []service.AnnotationInput{{Start: 1, End: 3, Label: "tone", Value: "sad"}}
	if err = e.annotations.Submit(e.ctx, annotator, a.ID, a.LockVersion, valid); err != nil {
		t.Fatalf("valid retry failed: %v", err)
	}
}

func TestConcurrentAnnotationSubmissionHasSingleWinner(t *testing.T) {
	e := newIntegrationEnv(t)
	c := e.prepareAcceptedCorpus()
	research := e.principals[domain.RoleResearcher]
	annotator := e.principals[domain.RoleAnnotator]
	a, err := e.annotations.Assign(e.ctx, research, c.version.ID, annotator.UserID, "syntax", e.clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- e.annotations.Submit(e.ctx, annotator, a.ID, a.LockVersion, []service.AnnotationInput{{Start: i * 10, End: i*10 + 2, Label: "syntax", Value: fmt.Sprintf("v%d", i)}})
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if apperr.IsCode(err, apperr.CodeConflict) {
			conflicts++
		} else {
			t.Fatalf("unexpected concurrent result: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("want one success one conflict, got success=%d conflict=%d", successes, conflicts)
	}
}

func TestAssignmentQuotaReleasedAfterSubmission(t *testing.T) {
	e := newIntegrationEnv(t)
	arch := e.principals[domain.RoleArchivist]
	research := e.principals[domain.RoleResearcher]
	annotator := e.principals[domain.RoleAnnotator]
	b, err := e.collections.CreateBatch(e.ctx, arch, "QUOTA", "Quota", "Baltic", 1, e.clock.Now().Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	_ = e.collections.OpenBatch(e.ctx, arch, b.ID, b.Version)
	m, _, _ := e.collections.ImportMaterial(e.ctx, arch, b.ID, "s", "Text", "urn:t", "sum", "et")
	_, _ = e.collections.GrantRights(e.ctx, arch, m.ID, "all", "Archive", e.clock.Now().Add(-time.Hour), e.clock.Now().Add(time.Hour))
	v, _ := e.collections.CreateVersion(e.ctx, research, m.ID, 1, "content", nil)
	_ = e.collections.FreezeVersion(e.ctx, research, v.ID)
	first, err := e.annotations.Assign(e.ctx, research, v.ID, annotator.UserID, "layer-a", e.clock.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.annotations.Assign(e.ctx, research, v.ID, annotator.UserID, "layer-b", e.clock.Now().Add(time.Hour)); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("quota over-allocation accepted: %v", err)
	}
	if err = e.annotations.Submit(e.ctx, annotator, first.ID, first.LockVersion, []service.AnnotationInput{{Start: 0, End: 1, Label: "x", Value: "y"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.annotations.Assign(e.ctx, research, v.ID, annotator.UserID, "layer-b", e.clock.Now().Add(time.Hour)); err != nil {
		t.Fatalf("completed work did not release quota: %v", err)
	}
}

func TestAnalysisJobRequiresAcceptedAnnotations(t *testing.T) {
	e := newIntegrationEnv(t)
	arch := e.principals[domain.RoleArchivist]
	research := e.principals[domain.RoleResearcher]
	b, _ := e.collections.CreateBatch(e.ctx, arch, "JOB", "Jobs", "Caribbean", 2, e.clock.Now().Add(time.Hour))
	_ = e.collections.OpenBatch(e.ctx, arch, b.ID, b.Version)
	m, _, _ := e.collections.ImportMaterial(e.ctx, arch, b.ID, "s", "Text", "urn:t", "sum", "fr")
	_, _ = e.collections.GrantRights(e.ctx, arch, m.ID, "all", "Archive", e.clock.Now().Add(-time.Hour), e.clock.Now().Add(time.Hour))
	v, _ := e.collections.CreateVersion(e.ctx, research, m.ID, 1, "content", nil)
	_ = e.collections.FreezeVersion(e.ctx, research, v.ID)
	if _, err := e.analysis.Queue(e.ctx, research, v.ID, "topic-model", `{"topics":4}`); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("analysis without reviewed annotation accepted: %v", err)
	}
}

func TestJobClaimCheckpointCompletionAndFindingWithdrawal(t *testing.T) {
	e := newIntegrationEnv(t)
	c := e.prepareAcceptedCorpus()
	research := e.principals[domain.RoleResearcher]
	ethics := e.principals[domain.RoleEthicsReviewer]
	job, err := e.analysis.Queue(e.ctx, research, c.version.ID, "topic-model", `{"topics":4}`)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := e.store.ClaimJob(e.ctx, "worker-a", e.clock.Now().Add(time.Minute), e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != job.ID {
		t.Fatalf("claimed wrong job %d", claimed.ID)
	}
	if err = claimed.SaveCheckpoint("worker-a", "normalize", e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err = e.store.SaveJobCheckpoint(e.ctx, claimed, "worker-a"); err != nil {
		t.Fatal(err)
	}
	if err = claimed.Complete("worker-a", `{"topics":["memory"]}`, e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err = e.store.CompleteJob(e.ctx, claimed, "worker-a"); err != nil {
		t.Fatal(err)
	}
	finding, err := e.analysis.CreateFinding(e.ctx, research, job.ID, "Memory Motif", "Memory recurs across the corpus.", "dh:memory:1", `{"version_id":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.analysis.PublishFinding(e.ctx, research, finding.ID, finding.Version); err != nil {
		t.Fatal(err)
	}
	published, err := e.analysis.Finding(e.ctx, research, finding.ID)
	if err != nil {
		t.Fatal(err)
	}
	if published.Status != domain.FindingPublished {
		t.Fatalf("finding not published %+v", published)
	}
	count, err := e.analysis.WithdrawMaterial(e.ctx, ethics, c.material.ID, "rights grant revoked")
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("want one withdrawn finding, got %d", count)
	}
	withdrawn, _ := e.analysis.Finding(e.ctx, research, finding.ID)
	if withdrawn.Status != domain.FindingWithdrawn || withdrawn.WithdrawalReason == nil {
		t.Fatalf("finding not withdrawn %+v", withdrawn)
	}
	material, _ := e.store.GetMaterial(e.ctx, c.material.ID)
	if material.Status != domain.MaterialIsolated {
		t.Fatalf("material not isolated %+v", material)
	}
	version, _ := e.store.GetVersion(e.ctx, c.version.ID)
	if version.Status != domain.VersionIsolated {
		t.Fatalf("version not isolated %+v", version)
	}
}

func TestExpiredJobLeaseRecoversAcrossWorkerRestart(t *testing.T) {
	e := newIntegrationEnv(t)
	c := e.prepareAcceptedCorpus()
	job, err := e.analysis.Queue(e.ctx, e.principals[domain.RoleResearcher], c.version.ID, "keywords", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := e.store.ClaimJob(e.ctx, "dead-worker", e.clock.Now().Add(time.Minute), e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != job.ID {
		t.Fatal("wrong job claimed")
	}
	e.clock.Advance(2 * time.Minute)
	recovered, err := e.store.RecoverExpiredJobs(e.ctx, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if recovered != 1 {
		t.Fatalf("want one recovery, got %d", recovered)
	}
	reclaimed, err := e.store.ClaimJob(e.ctx, "new-worker", e.clock.Now().Add(time.Minute), e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if reclaimed.Attempts != 2 || reclaimed.LeaseOwner == nil || *reclaimed.LeaseOwner != "new-worker" {
		t.Fatalf("unexpected reclaimed job %+v", reclaimed)
	}
}

func TestFailedJobUsesBackoffThenBecomesPermanent(t *testing.T) {
	e := newIntegrationEnv(t)
	c := e.prepareAcceptedCorpus()
	job, err := e.analysis.Queue(e.ctx, e.principals[domain.RoleResearcher], c.version.ID, "keywords", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 3; attempt++ {
		claimed, err := e.store.ClaimJob(e.ctx, "worker", e.clock.Now().Add(time.Minute), e.clock.Now())
		if err != nil {
			t.Fatalf("claim attempt %d: %v", attempt, err)
		}
		if claimed.ID != job.ID {
			t.Fatal("wrong job")
		}
		if err = claimed.Fail("worker", errors.New("processor unavailable"), time.Second, e.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if err = e.store.FailJob(e.ctx, claimed, "worker"); err != nil {
			t.Fatal(err)
		}
		stored, _ := e.store.GetJob(e.ctx, job.ID)
		if attempt < 3 {
			if stored.State != domain.JobRetryWait {
				t.Fatalf("attempt %d should retry, got %s", attempt, stored.State)
			}
			e.clock.Advance(time.Second)
		} else if stored.State != domain.JobFailed {
			t.Fatalf("final attempt should fail permanently, got %s", stored.State)
		}
	}
}

func TestDatabaseStateSurvivesCloseAndReopen(t *testing.T) {
	e := newIntegrationEnv(t)
	c := e.prepareAcceptedCorpus()
	if err := e.store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := sqlite.Open(e.ctx, e.path)
	if err != nil {
		t.Fatal(err)
	}
	e.store = reopened
	b, err := reopened.GetBatch(e.ctx, c.batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b.Code != "B-2026" || b.Status != domain.BatchOpen {
		t.Fatalf("batch not recovered %+v", b)
	}
	m, err := reopened.GetMaterial(e.ctx, c.material.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m.Checksum != "checksum-a" {
		t.Fatalf("material not recovered %+v", m)
	}
	a, err := reopened.GetAssignment(e.ctx, c.assignment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != domain.AssignmentAccepted {
		t.Fatalf("assignment not recovered %+v", a)
	}
}

func TestContextCancellationPropagatesToRepository(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	_, err := e.store.GetBatch(ctx, 1)
	if err == nil {
		t.Fatal("cancelled context unexpectedly executed query")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("context cancellation was not preserved: %v", err)
	}
}

func TestRoleBoundariesAcrossServices(t *testing.T) {
	e := newIntegrationEnv(t)
	c := e.prepareAcceptedCorpus()
	roles := []domain.Role{domain.RoleArchivist, domain.RoleResearcher, domain.RoleAnnotator, domain.RoleEthicsReviewer}
	for _, role := range roles {
		t.Run(string(role), func(t *testing.T) {
			p := e.principals[role]
			_, queueErr := e.analysis.Queue(e.ctx, p, c.version.ID, "keywords", `{}`)
			if role == domain.RoleResearcher {
				if queueErr != nil {
					t.Fatalf("researcher queue denied: %v", queueErr)
				}
			} else if !apperr.IsCode(queueErr, apperr.CodeForbidden) {
				t.Fatalf("role %s unexpectedly queued job: %v", role, queueErr)
			}
		})
	}
	if _, err := e.analysis.WithdrawMaterial(e.ctx, e.principals[domain.RoleArchivist], c.material.ID, "test"); !apperr.IsCode(err, apperr.CodeForbidden) {
		t.Fatalf("archivist performed ethics withdrawal: %v", err)
	}
}
