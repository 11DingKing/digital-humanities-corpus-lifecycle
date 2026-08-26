package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/service"
)

type blockingImportStore struct {
	repository.Store
	entered chan struct{}
	release chan struct{}
}

func (s *blockingImportStore) ImportMaterial(ctx context.Context, material domain.Material, method, path string, actorID int64, requestID string) (domain.Material, bool, error) {
	close(s.entered)
	select {
	case <-ctx.Done():
		return domain.Material{}, false, ctx.Err()
	case <-s.release:
	}
	material.ID = 73
	return material, false, nil
}

func TestConcurrentDuplicateImportWaitsForPersistedOwner(t *testing.T) {
	store := &blockingImportStore{entered: make(chan struct{}), release: make(chan struct{})}
	c := clock.NewManual(time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC))
	collections := service.NewCollection(store, c)
	principal := domain.Principal{UserID: 8, Role: domain.RoleArchivist}
	results := make(chan domain.Material, 2)
	call := func() {
		material, _, _ := collections.ImportMaterial(context.Background(), principal, 9, "field-77", "Diary", "urn:diary:77", "sum-77", "pl")
		results <- material
	}
	go call()
	<-store.entered
	go call()

	select {
	case material := <-results:
		close(store.release)
		<-results
		t.Fatalf("duplicate returned before owner persisted: %+v", material)
	case <-time.After(100 * time.Millisecond):
		close(store.release)
	}
	first, second := <-results, <-results
	if first.ID != 73 || second.ID != 73 {
		t.Fatalf("callers did not receive the persisted material: first=%+v second=%+v", first, second)
	}
}
