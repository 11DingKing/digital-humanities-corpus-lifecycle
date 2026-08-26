package domain_test

import (
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

var fixedNow = time.Date(2026, 8, 26, 9, 0, 0, 0, time.UTC)

func TestRolesAndAuthorization(t *testing.T) {
	roles := []domain.Role{domain.RoleArchivist, domain.RoleResearcher, domain.RoleAnnotator, domain.RoleEthicsReviewer}
	for _, role := range roles {
		if !role.Valid() {
			t.Fatalf("expected %q to be valid", role)
		}
		p := domain.Principal{UserID: 1, Role: role}
		if err := domain.RequireRole(p, role); err != nil {
			t.Fatalf("role %q should authorize itself: %v", role, err)
		}
	}
	if domain.Role("observer").Valid() {
		t.Fatal("unexpected observer role")
	}
	err := domain.RequireRole(domain.Principal{Role: domain.RoleAnnotator}, domain.RoleArchivist, domain.RoleResearcher)
	if !apperr.IsCode(err, apperr.CodeForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
}

func TestNewUserValidationAndNormalization(t *testing.T) {
	tests := []struct {
		name, email, display, hash string
		role                       domain.Role
		wantCode                   apperr.Code
	}{
		{"normalizes", "  Scholar@Example.Test ", " Researcher ", "hash", domain.RoleResearcher, ""},
		{"email required", "bad", "Researcher", "hash", domain.RoleResearcher, apperr.CodeInvalid},
		{"name required", "a@example.test", " ", "hash", domain.RoleResearcher, apperr.CodeInvalid},
		{"role valid", "a@example.test", "Name", "hash", domain.Role("wrong"), apperr.CodeInvalid},
		{"hash required", "a@example.test", "Name", "", domain.RoleResearcher, apperr.CodeInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := domain.NewUser(tt.email, tt.display, tt.role, tt.hash, fixedNow)
			if tt.wantCode != "" {
				if !apperr.IsCode(err, tt.wantCode) {
					t.Fatalf("want %s, got %v", tt.wantCode, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if u.Email != "scholar@example.test" || u.DisplayName != "Researcher" {
				t.Fatalf("not normalized: %+v", u)
			}
			if !u.CreatedAt.Equal(fixedNow) {
				t.Fatalf("unexpected time %s", u.CreatedAt)
			}
		})
	}
}

func TestSessionActiveLifecycle(t *testing.T) {
	s := domain.Session{ExpiresAt: fixedNow.Add(time.Hour)}
	if !s.Active(fixedNow) {
		t.Fatal("fresh session should be active")
	}
	if s.Active(fixedNow.Add(time.Hour)) {
		t.Fatal("session is not active exactly at expiry")
	}
	revoked := fixedNow.Add(time.Minute)
	s.RevokedAt = &revoked
	if s.Active(fixedNow) {
		t.Fatal("revoked session should be inactive")
	}
}

func TestCollectionBatchStateMachine(t *testing.T) {
	b, err := domain.NewBatch("field-26", "Field Notes", "Balkans", 3, fixedNow.Add(24*time.Hour), 7, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if b.Status != domain.BatchDraft || b.Version != 1 {
		t.Fatalf("unexpected initial batch %+v", b)
	}
	for _, next := range []domain.BatchStatus{domain.BatchOpen, domain.BatchSealed, domain.BatchArchived} {
		previous := b.Version
		if err = b.Transition(next, fixedNow.Add(time.Duration(previous)*time.Minute)); err != nil {
			t.Fatalf("transition to %s: %v", next, err)
		}
		if b.Version != previous+1 {
			t.Fatalf("version did not advance")
		}
	}
	if err = b.Transition(domain.BatchOpen, fixedNow); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("archived batch reopened: %v", err)
	}
}

func TestCollectionBatchValidation(t *testing.T) {
	tests := []struct {
		name, code, title, region string
		quota                     int
		deadline                  time.Time
	}{
		{"code", "", "Title", "Region", 1, fixedNow.Add(time.Hour)},
		{"title", "C", "", "Region", 1, fixedNow.Add(time.Hour)},
		{"region", "C", "Title", "", 1, fixedNow.Add(time.Hour)},
		{"quota", "C", "Title", "Region", 0, fixedNow.Add(time.Hour)},
		{"deadline", "C", "Title", "Region", 1, fixedNow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := domain.NewBatch(tt.code, tt.title, tt.region, tt.quota, tt.deadline, 1, fixedNow)
			if !apperr.IsCode(err, apperr.CodeInvalid) {
				t.Fatalf("expected invalid, got %v", err)
			}
		})
	}
}

func TestMaterialValidation(t *testing.T) {
	m, err := domain.NewMaterial(4, " archive-1 ", " Letter ", "urn:archive:1", "abc", "fr", fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if m.SourceKey != "archive-1" || m.Title != "Letter" || m.Status != domain.MaterialActive {
		t.Fatalf("unexpected material %+v", m)
	}
	tests := []struct {
		name                                string
		batch                               int64
		key, title, uri, checksum, language string
	}{
		{"batch", 0, "key", "title", "uri", "sum", "fr"}, {"key", 1, "", "title", "uri", "sum", "fr"}, {"title", 1, "key", "", "uri", "sum", "fr"}, {"uri", 1, "key", "title", "", "sum", "fr"}, {"checksum", 1, "key", "title", "uri", "", "fr"}, {"language", 1, "key", "title", "uri", "sum", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := domain.NewMaterial(tt.batch, tt.key, tt.title, tt.uri, tt.checksum, tt.language, fixedNow)
			if !apperr.IsCode(err, apperr.CodeInvalid) {
				t.Fatalf("expected invalid, got %v", err)
			}
		})
	}
}

func TestRightsGrantWindowAndScope(t *testing.T) {
	g, err := domain.NewRightsGrant(1, "research", "Archive", fixedNow, fixedNow.Add(time.Hour), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if !g.Allows(fixedNow, "research") {
		t.Fatal("grant should include its starting instant")
	}
	if g.Allows(fixedNow.Add(time.Hour), "research") {
		t.Fatal("grant should exclude its ending instant")
	}
	if g.Allows(fixedNow, "publication") {
		t.Fatal("scope should be enforced")
	}
	all, _ := domain.NewRightsGrant(1, "all", "Archive", fixedNow, fixedNow.Add(time.Hour), fixedNow)
	if !all.Allows(fixedNow, "publication") {
		t.Fatal("all scope should cover publication")
	}
	all.Status = "revoked"
	if all.Allows(fixedNow, "research") {
		t.Fatal("revoked grant should not allow use")
	}
	if _, err = domain.NewRightsGrant(1, "research", "Archive", fixedNow, fixedNow, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatalf("invalid interval accepted: %v", err)
	}
}

func TestTextVersionLifecycle(t *testing.T) {
	v, err := domain.NewTextVersion(1, 1, "Bonjour", "hash", nil, 3, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != domain.VersionDraft {
		t.Fatalf("unexpected status %s", v.Status)
	}
	if err = v.Freeze(); err != nil {
		t.Fatal(err)
	}
	if err = v.Freeze(); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("double freeze accepted: %v", err)
	}
	v2, _ := domain.NewTextVersion(1, 2, "Salut", "hash2", nil, 3, fixedNow)
	if err = v2.Isolate(); err != nil {
		t.Fatal(err)
	}
	if v2.Status != domain.VersionIsolated {
		t.Fatal("version not isolated")
	}
	v3 := domain.TextVersion{Status: domain.VersionSuperseded}
	if err = v3.Isolate(); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("superseded version isolated: %v", err)
	}
}

func TestTextVersionValidation(t *testing.T) {
	tests := []struct {
		name          string
		material      int64
		number        int
		content, hash string
	}{{"material", 0, 1, "text", "h"}, {"number", 1, 0, "text", "h"}, {"content", 1, 1, "", "h"}, {"hash", 1, 1, "text", ""}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := domain.NewTextVersion(tt.material, tt.number, tt.content, tt.hash, nil, 1, fixedNow)
			if !apperr.IsCode(err, apperr.CodeInvalid) {
				t.Fatalf("expected invalid, got %v", err)
			}
		})
	}
}

func TestAssignmentStateMachine(t *testing.T) {
	a, err := domain.NewAssignment(2, 3, "entities", fixedNow.Add(time.Hour), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Transition(domain.AssignmentInProgress, fixedNow.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err = a.Transition(domain.AssignmentSubmitted, fixedNow.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err = a.Transition(domain.AssignmentConflicted, fixedNow.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err = a.Transition(domain.AssignmentAccepted, fixedNow.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if a.LockVersion != 5 {
		t.Fatalf("want version 5, got %d", a.LockVersion)
	}
	if err = a.Transition(domain.AssignmentRejected, fixedNow); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("terminal assignment changed: %v", err)
	}
}

func TestAssignmentDeadlineAndValidation(t *testing.T) {
	if _, err := domain.NewAssignment(1, 1, "layer", fixedNow, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatalf("expired assignment created: %v", err)
	}
	a, _ := domain.NewAssignment(1, 1, "layer", fixedNow.Add(time.Minute), fixedNow)
	if err := a.Transition(domain.AssignmentInProgress, fixedNow.Add(2*time.Minute)); !apperr.IsCode(err, apperr.CodeExpired) {
		t.Fatalf("late work accepted: %v", err)
	}
	tests := []struct {
		version, annotator int64
		layer              string
	}{{0, 1, "layer"}, {1, 0, "layer"}, {1, 1, ""}}
	for _, tt := range tests {
		if _, err := domain.NewAssignment(tt.version, tt.annotator, tt.layer, fixedNow.Add(time.Hour), fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
			t.Fatalf("invalid assignment accepted: %+v", tt)
		}
	}
}

func TestAnnotationSpanValidation(t *testing.T) {
	a, err := domain.NewAnnotation(1, 0, 5, "person", "A", 1, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if a.SpanEnd != 5 || a.Label != "person" {
		t.Fatalf("unexpected annotation %+v", a)
	}
	tests := []struct {
		assignment   int64
		start, end   int
		label, value string
		revision     int
	}{{0, 0, 1, "l", "v", 1}, {1, -1, 1, "l", "v", 1}, {1, 2, 2, "l", "v", 1}, {1, 0, 1, "", "v", 1}, {1, 0, 1, "l", "", 1}, {1, 0, 1, "l", "v", 0}}
	for _, tt := range tests {
		if _, err := domain.NewAnnotation(tt.assignment, tt.start, tt.end, tt.label, tt.value, tt.revision, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
			t.Fatalf("invalid annotation accepted: %+v", tt)
		}
	}
}

func TestComputeJobLifecycle(t *testing.T) {
	j, err := domain.NewComputeJob(2, "topic-model", `{"topics":8}`, 3, 4, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if err = j.Claim("worker-a", fixedNow.Add(time.Minute), fixedNow); err != nil {
		t.Fatal(err)
	}
	if j.State != domain.JobRunning || j.Attempts != 1 || j.LeaseOwner == nil {
		t.Fatalf("unexpected claim %+v", j)
	}
	if err = j.SaveCheckpoint("worker-b", "normalize", fixedNow); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("foreign worker saved: %v", err)
	}
	if err = j.SaveCheckpoint("worker-a", "normalize", fixedNow); err != nil {
		t.Fatal(err)
	}
	if err = j.Complete("worker-a", `{"ok":true}`, fixedNow); err != nil {
		t.Fatal(err)
	}
	if j.State != domain.JobSucceeded || j.ResultJSON == nil || j.LeaseOwner != nil {
		t.Fatalf("unexpected completion %+v", j)
	}
}

func TestComputeJobRetryAndPermanentFailure(t *testing.T) {
	j, _ := domain.NewComputeJob(2, "keywords", `{}`, 2, 4, fixedNow)
	if err := j.Claim("w", fixedNow.Add(time.Minute), fixedNow); err != nil {
		t.Fatal(err)
	}
	if err := j.Fail("w", apperr.New(apperr.CodeUnavailable, "temporary"), time.Second, fixedNow); err != nil {
		t.Fatal(err)
	}
	if j.State != domain.JobRetryWait || !j.NextAttemptAt.Equal(fixedNow.Add(time.Second)) {
		t.Fatalf("unexpected retry %+v", j)
	}
	if err := j.Claim("w", fixedNow.Add(time.Minute), fixedNow); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("claimed before retry window: %v", err)
	}
	if err := j.Claim("w", fixedNow.Add(2*time.Minute), fixedNow.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := j.Fail("w", apperr.New(apperr.CodeInternal, "permanent"), time.Second, fixedNow.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if j.State != domain.JobFailed {
		t.Fatalf("want failed, got %s", j.State)
	}
}

func TestComputeJobLeaseValidation(t *testing.T) {
	j, _ := domain.NewComputeJob(1, "a", "{}", 1, 1, fixedNow)
	if err := j.Claim("", fixedNow.Add(time.Second), fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatalf("empty owner accepted: %v", err)
	}
	if err := j.Claim("w", fixedNow, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatalf("invalid lease accepted: %v", err)
	}
	j.State = domain.JobSucceeded
	if err := j.Claim("w", fixedNow.Add(time.Second), fixedNow); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("terminal job claimed: %v", err)
	}
	if _, err := domain.NewComputeJob(0, "a", "{}", 1, 1, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatal("missing version accepted")
	}
	if _, err := domain.NewComputeJob(1, "", "{}", 1, 1, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatal("missing algorithm accepted")
	}
	if _, err := domain.NewComputeJob(1, "a", "", 1, 1, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatal("missing parameters accepted")
	}
	if _, err := domain.NewComputeJob(1, "a", "{}", 0, 1, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatal("zero retries accepted")
	}
}

func TestFindingLifecycle(t *testing.T) {
	f, err := domain.NewFinding(2, "Motif", "A claim", "cite-1", `{"version":3}`, 5, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Publish(fixedNow.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if f.Status != domain.FindingPublished || f.Version != 2 {
		t.Fatalf("unexpected publish %+v", f)
	}
	if err = f.Withdraw("rights expired", fixedNow.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if f.Status != domain.FindingWithdrawn || f.WithdrawalReason == nil || f.Version != 3 {
		t.Fatalf("unexpected withdrawal %+v", f)
	}
	if err = f.Publish(fixedNow); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("withdrawn finding published: %v", err)
	}
}

func TestFindingValidationAndIllegalTransitions(t *testing.T) {
	tests := []struct {
		job                             int64
		title, claim, citation, lineage string
	}{{0, "t", "c", "k", "{}"}, {1, "", "c", "k", "{}"}, {1, "t", "", "k", "{}"}, {1, "t", "c", "", "{}"}, {1, "t", "c", "k", ""}}
	for _, tt := range tests {
		if _, err := domain.NewFinding(tt.job, tt.title, tt.claim, tt.citation, tt.lineage, 1, fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
			t.Fatalf("invalid finding accepted: %+v", tt)
		}
	}
	f, _ := domain.NewFinding(1, "t", "c", "k", "{}", 1, fixedNow)
	if err := f.Withdraw("reason", fixedNow); !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("draft withdrawal accepted: %v", err)
	}
	_ = f.Publish(fixedNow)
	if err := f.Withdraw(" ", fixedNow); !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatalf("blank reason accepted: %v", err)
	}
}
