package service

import (
	"context"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
)

type AnalysisService struct {
	store       repository.Store
	clock       clock.Clock
	maxAttempts int
}

func NewAnalysis(store repository.Store, c clock.Clock, maxAttempts int) *AnalysisService {
	return &AnalysisService{store: store, clock: c, maxAttempts: maxAttempts}
}
func (s *AnalysisService) Queue(ctx context.Context, p domain.Principal, versionID int64, algorithm, parameters string) (domain.ComputeJob, error) {
	if err := domain.RequireRole(p, domain.RoleResearcher); err != nil {
		return domain.ComputeJob{}, err
	}
	j, err := domain.NewComputeJob(versionID, algorithm, parameters, s.maxAttempts, p.UserID, s.clock.Now())
	if err != nil {
		return j, err
	}
	opCtx, cancel := operationContext(ctx)
	defer cancel()
	return s.store.CreateJob(opCtx, j, p.UserID, RequestID(ctx))
}
func (s *AnalysisService) Get(ctx context.Context, p domain.Principal, id int64) (domain.ComputeJob, error) {
	if err := domain.RequireRole(p, domain.RoleResearcher, domain.RoleArchivist, domain.RoleEthicsReviewer); err != nil {
		return domain.ComputeJob{}, err
	}
	return s.store.GetJob(ctx, id)
}
func (s *AnalysisService) CreateFinding(ctx context.Context, p domain.Principal, jobID int64, title, claim, citation, lineage string) (domain.ResearchFinding, error) {
	if err := domain.RequireRole(p, domain.RoleResearcher); err != nil {
		return domain.ResearchFinding{}, err
	}
	f, err := domain.NewFinding(jobID, title, claim, citation, lineage, p.UserID, s.clock.Now())
	if err != nil {
		return f, err
	}
	return s.store.CreateFinding(ctx, f, p.UserID, RequestID(ctx))
}
func (s *AnalysisService) PublishFinding(ctx context.Context, p domain.Principal, id, version int64) error {
	if err := domain.RequireRole(p, domain.RoleResearcher); err != nil {
		return err
	}
	f, err := s.store.GetFinding(ctx, id)
	if err != nil {
		return err
	}
	if f.Version != version {
		return apperr.New(apperr.CodeConflict, "finding version changed")
	}
	if err = f.Publish(s.clock.Now()); err != nil {
		return err
	}
	return s.store.PublishFinding(ctx, f, RequestID(ctx))
}
func (s *AnalysisService) WithdrawMaterial(ctx context.Context, p domain.Principal, materialID int64, reason string) (int, error) {
	if err := domain.RequireRole(p, domain.RoleEthicsReviewer); err != nil {
		return 0, err
	}
	return s.store.WithdrawFindingCascade(ctx, materialID, reason, p.UserID, RequestID(ctx), s.clock.Now())
}
func (s *AnalysisService) Finding(ctx context.Context, p domain.Principal, id int64) (domain.ResearchFinding, error) {
	if err := domain.RequireRole(p, domain.RoleResearcher, domain.RoleArchivist, domain.RoleEthicsReviewer); err != nil {
		return domain.ResearchFinding{}, err
	}
	return s.store.GetFinding(ctx, id)
}
func retryBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 6 {
		attempt = 6
	}
	return time.Duration(1<<(attempt-1)) * time.Second
}
