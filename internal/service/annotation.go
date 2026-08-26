package service

import (
	"context"
	"strings"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
)

type AnnotationService struct {
	store repository.Store
	clock clock.Clock
}

func NewAnnotation(store repository.Store, c clock.Clock) *AnnotationService {
	return &AnnotationService{store: store, clock: c}
}

func (s *AnnotationService) Assign(ctx context.Context, p domain.Principal, versionID, annotatorID int64, layer string, due time.Time) (domain.Assignment, error) {
	if err := domain.RequireRole(p, domain.RoleResearcher); err != nil {
		return domain.Assignment{}, err
	}
	a, err := domain.NewAssignment(versionID, annotatorID, layer, due, s.clock.Now())
	if err != nil {
		return a, err
	}
	return s.store.CreateAssignment(ctx, a, p.UserID, RequestID(ctx))
}

type AnnotationInput struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Label string `json:"label"`
	Value string `json:"value"`
}

func (s *AnnotationService) Submit(ctx context.Context, p domain.Principal, assignmentID, expectedVersion int64, inputs []AnnotationInput) error {
	if err := domain.RequireRole(p, domain.RoleAnnotator); err != nil {
		return err
	}
	if len(inputs) == 0 {
		return apperr.New(apperr.CodeInvalid, "at least one annotation is required")
	}
	opCtx, cancel := operationContext(ctx)
	defer cancel()
	a, err := s.store.GetAssignment(opCtx, assignmentID)
	if err != nil {
		return err
	}
	if a.AnnotatorID != p.UserID {
		return apperr.New(apperr.CodeForbidden, "assignment belongs to another annotator")
	}
	if a.LockVersion != expectedVersion {
		return apperr.New(apperr.CodeConflict, "assignment version changed")
	}
	now := s.clock.Now()
	if a.Status == domain.AssignmentAssigned {
		if err = a.Transition(domain.AssignmentInProgress, now); err != nil {
			return err
		}
	}
	if err = a.Transition(domain.AssignmentSubmitted, now); err != nil {
		return err
	}
	items := make([]domain.Annotation, 0, len(inputs))
	for _, in := range inputs {
		item, e := domain.NewAnnotation(a.ID, in.Start, in.End, in.Label, in.Value, int(a.LockVersion), now)
		if e != nil {
			return e
		}
		items = append(items, item)
	}
	return s.store.SubmitAnnotations(opCtx, a, items, expectedVersion, p.UserID, RequestID(ctx))
}

func (s *AnnotationService) Review(ctx context.Context, p domain.Principal, assignmentID, expectedVersion int64, decision, rationale string) error {
	if err := domain.RequireRole(p, domain.RoleEthicsReviewer); err != nil {
		return err
	}
	a, err := s.store.GetAssignment(ctx, assignmentID)
	if err != nil {
		return err
	}
	if a.LockVersion != expectedVersion {
		return apperr.New(apperr.CodeConflict, "assignment version changed")
	}
	var next domain.AssignmentStatus
	switch decision {
	case "accept":
		next = domain.AssignmentAccepted
	case "reject":
		next = domain.AssignmentRejected
	case "needs_adjudication":
		next = domain.AssignmentConflicted
	default:
		return apperr.New(apperr.CodeInvalid, "unsupported review decision")
	}
	now := s.clock.Now()
	if err = a.Transition(next, now); err != nil {
		return err
	}
	rationale = strings.TrimSpace(rationale)
	if rationale == "" {
		return apperr.New(apperr.CodeInvalid, "review rationale is required")
	}
	d := domain.ReviewDecision{AssignmentID: a.ID, ReviewerID: p.UserID, Decision: decision, Rationale: rationale, CreatedAt: now}
	return s.store.ReviewAssignment(ctx, a, d, RequestID(ctx))
}
