package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

func TestCancelledVersionCreationDoesNotPersist(t *testing.T) {
	e := newIntegrationEnv(t)
	archivist := e.principals[domain.RoleArchivist]
	researcher := e.principals[domain.RoleResearcher]
	batch, err := e.collections.CreateBatch(e.ctx, archivist, "CANCELLED", "Cancelled Import", "Baltic", 2, e.clock.Now().Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err = e.collections.OpenBatch(e.ctx, archivist, batch.ID, batch.Version); err != nil {
		t.Fatal(err)
	}
	material, _, err := e.collections.ImportMaterial(e.ctx, archivist, batch.ID, "cancelled-source", "Field diary", "urn:field:cancelled", "cancelled-sum", "lv")
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.collections.GrantRights(e.ctx, archivist, material.ID, "research", "Regional archive", e.clock.Now().Add(-time.Hour), e.clock.Now().Add(12*time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	cancelled, cancel := context.WithCancel(e.ctx)
	cancel()
	_, err = e.collections.CreateVersion(cancelled, researcher, material.ID, 1, "A version that must not be stored.", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled creation error = %v, want context.Canceled", err)
	}

	created, err := e.collections.CreateVersion(e.ctx, researcher, material.ID, 1, "The first committed version.", nil)
	if err != nil {
		t.Fatalf("version number was consumed by cancelled request: %v", err)
	}
	if created.VersionNo != 1 || created.Content != "The first committed version." {
		t.Fatalf("unexpected committed version: %+v", created)
	}
}
