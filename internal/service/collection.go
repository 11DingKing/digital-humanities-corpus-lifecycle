package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
)

type CollectionService struct {
	store repository.Store
	clock clock.Clock
}

func NewCollection(store repository.Store, c clock.Clock) *CollectionService {
	return &CollectionService{store: store, clock: c}
}

func (s *CollectionService) CreateBatch(ctx context.Context, p domain.Principal, code, title, region string, quota int, deadline time.Time) (domain.CollectionBatch, error) {
	if err := domain.RequireRole(p, domain.RoleArchivist); err != nil {
		return domain.CollectionBatch{}, err
	}
	b, err := domain.NewBatch(code, title, region, quota, deadline, p.UserID, s.clock.Now())
	if err != nil {
		return b, err
	}
	return s.store.CreateBatch(ctx, b, RequestID(ctx))
}
func (s *CollectionService) OpenBatch(ctx context.Context, p domain.Principal, id, version int64) error {
	if err := domain.RequireRole(p, domain.RoleArchivist); err != nil {
		return err
	}
	return s.store.TransitionBatch(ctx, id, version, domain.BatchOpen, s.clock.Now(), p.UserID, RequestID(ctx))
}
func (s *CollectionService) SealBatch(ctx context.Context, p domain.Principal, id, version int64) error {
	if err := domain.RequireRole(p, domain.RoleArchivist); err != nil {
		return err
	}
	return s.store.TransitionBatch(ctx, id, version, domain.BatchSealed, s.clock.Now(), p.UserID, RequestID(ctx))
}
func (s *CollectionService) GetBatch(ctx context.Context, p domain.Principal, id int64) (domain.CollectionBatch, error) {
	if err := domain.RequireRole(p, domain.RoleArchivist, domain.RoleResearcher, domain.RoleEthicsReviewer); err != nil {
		return domain.CollectionBatch{}, err
	}
	return s.store.GetBatch(ctx, id)
}

func (s *CollectionService) ImportMaterial(ctx context.Context, p domain.Principal, batchID int64, sourceKey, title, uri, checksum, language string) (domain.Material, bool, error) {
	if err := domain.RequireRole(p, domain.RoleArchivist); err != nil {
		return domain.Material{}, false, err
	}
	m, err := domain.NewMaterial(batchID, sourceKey, title, uri, checksum, language, s.clock.Now())
	if err != nil {
		return m, false, err
	}
	key := fmt.Sprintf("%p:%d:%s:%s", s.store, batchID, sourceKey, checksum)
	reservation := &importReservation{}
	actual, loaded := materialImports.LoadOrStore(key, reservation)
	if loaded {
		prior := actual.(*importReservation)
		return prior.material, true, prior.err
	}
	defer materialImports.Delete(key)
	reservation.material, reservation.replayed, reservation.err = s.store.ImportMaterial(ctx, m, "POST", "/v1/materials", p.UserID, RequestID(ctx))
	return reservation.material, reservation.replayed, reservation.err
}
func (s *CollectionService) GrantRights(ctx context.Context, p domain.Principal, materialID int64, scope, grantor string, from, until time.Time) (domain.RightsGrant, error) {
	if err := domain.RequireRole(p, domain.RoleArchivist, domain.RoleEthicsReviewer); err != nil {
		return domain.RightsGrant{}, err
	}
	g, err := domain.NewRightsGrant(materialID, scope, grantor, from, until, s.clock.Now())
	if err != nil {
		return g, err
	}
	return s.store.CreateRightsGrant(ctx, g, p.UserID, RequestID(ctx))
}
func (s *CollectionService) CreateVersion(ctx context.Context, p domain.Principal, materialID int64, versionNo int, content string, parent *int64) (domain.TextVersion, error) {
	if err := domain.RequireRole(p, domain.RoleArchivist, domain.RoleResearcher); err != nil {
		return domain.TextVersion{}, err
	}
	if _, err := s.store.ActiveRightsGrant(ctx, materialID, "research", s.clock.Now()); err != nil {
		return domain.TextVersion{}, err
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(content)))
	v, err := domain.NewTextVersion(materialID, versionNo, content, hex.EncodeToString(sum[:]), parent, p.UserID, s.clock.Now())
	if err != nil {
		return v, err
	}
	return s.store.CreateTextVersion(ctx, v, p.UserID, RequestID(ctx))
}
func (s *CollectionService) FreezeVersion(ctx context.Context, p domain.Principal, versionID int64) error {
	if err := domain.RequireRole(p, domain.RoleResearcher); err != nil {
		return err
	}
	v, err := s.store.GetVersion(ctx, versionID)
	if err != nil {
		return err
	}
	if _, err = s.store.ActiveRightsGrant(ctx, v.MaterialID, "research", s.clock.Now()); err != nil {
		return err
	}
	return s.store.FreezeVersion(ctx, v.ID, v.MaterialID, s.clock.Now(), p.UserID, RequestID(ctx))
}
