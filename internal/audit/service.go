package audit

import (
	"context"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
)

type Service struct{ store repository.Store }

func New(store repository.Store) *Service { return &Service{store: store} }
func (s *Service) List(ctx context.Context, p domain.Principal, objectType string, objectID int64, limit int) ([]repository.AuditEvent, error) {
	if err := domain.RequireRole(p, domain.RoleArchivist, domain.RoleEthicsReviewer); err != nil {
		return nil, err
	}
	return s.store.ListAudit(ctx, objectType, objectID, limit)
}
