package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

func (s *Store) CreateBatch(ctx context.Context, b domain.CollectionBatch, requestID string) (domain.CollectionBatch, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return b, fmt.Errorf("begin create batch: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO collection_batches(code,title,region,status,annotation_quota,research_deadline,version,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, b.Code, b.Title, b.Region, b.Status, b.AnnotationQuota, formatTime(b.ResearchDeadline), b.Version, b.CreatedBy, formatTime(b.CreatedAt), formatTime(b.UpdatedAt))
	if err != nil {
		return b, apperr.Wrap(apperr.CodeConflict, "batch code already exists", err)
	}
	b.ID, _ = res.LastInsertId()
	actor := b.CreatedBy
	if err = audit(ctx, tx, &actor, requestID, "batch.created", "collection_batch", b.ID, "success", `{"status":"draft"}`, b.CreatedAt); err != nil {
		return b, fmt.Errorf("audit batch creation: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return b, fmt.Errorf("commit batch creation: %w", err)
	}
	return b, nil
}

func (s *Store) GetBatch(ctx context.Context, id int64) (domain.CollectionBatch, error) {
	var b domain.CollectionBatch
	var status, deadline, created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT id,code,title,region,status,annotation_quota,research_deadline,version,created_by,created_at,updated_at FROM collection_batches WHERE id=?`, id).Scan(&b.ID, &b.Code, &b.Title, &b.Region, &status, &b.AnnotationQuota, &deadline, &b.Version, &b.CreatedBy, &created, &updated)
	if err == sql.ErrNoRows {
		return b, apperr.New(apperr.CodeNotFound, "collection batch not found")
	}
	if err != nil {
		return b, fmt.Errorf("get batch: %w", err)
	}
	b.Status = domain.BatchStatus(status)
	b.ResearchDeadline, _ = parseTime(deadline)
	b.CreatedAt, _ = parseTime(created)
	b.UpdatedAt, _ = parseTime(updated)
	return b, nil
}

func (s *Store) TransitionBatch(ctx context.Context, id, version int64, next domain.BatchStatus, now time.Time, actorID int64, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin batch transition: %w", err)
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM collection_batches WHERE id=?", id).Scan(&current); err == sql.ErrNoRows {
		return apperr.New(apperr.CodeNotFound, "collection batch not found")
	}
	if err != nil {
		return fmt.Errorf("read batch state: %w", err)
	}
	b := domain.CollectionBatch{Status: domain.BatchStatus(current), Version: version}
	if err = b.Transition(next, now); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE collection_batches SET status=?,version=version+1,updated_at=? WHERE id=? AND version=?", next, formatTime(now), id, version)
	if err != nil {
		return fmt.Errorf("update batch: %w", err)
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return apperr.New(apperr.CodeConflict, "collection batch version changed")
	}
	if err = audit(ctx, tx, &actorID, requestID, "batch.transitioned", "collection_batch", id, "success", fmt.Sprintf(`{"from":%q,"to":%q}`, current, next), now); err != nil {
		return fmt.Errorf("audit batch transition: %w", err)
	}
	return tx.Commit()
}

func (s *Store) ImportMaterial(ctx context.Context, m domain.Material, method, path string, actorID int64, requestID string) (domain.Material, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return m, false, fmt.Errorf("begin material import: %w", err)
	}
	defer tx.Rollback()
	var batchStatus string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM collection_batches WHERE id=?", m.BatchID).Scan(&batchStatus); err == sql.ErrNoRows {
		return m, false, apperr.New(apperr.CodeNotFound, "collection batch not found")
	}
	if err != nil {
		return m, false, fmt.Errorf("read collection batch: %w", err)
	}
	if batchStatus != "open" {
		return m, false, apperr.New(apperr.CodeConflict, "materials can only be imported into open batches")
	}
	var existing domain.Material
	var status, created, updated string
	err = tx.QueryRowContext(ctx, `SELECT id,batch_id,source_key,title,source_uri,checksum,language,status,created_at,updated_at FROM materials WHERE batch_id=? AND source_key=?`, m.BatchID, m.SourceKey).Scan(&existing.ID, &existing.BatchID, &existing.SourceKey, &existing.Title, &existing.SourceURI, &existing.Checksum, &existing.Language, &status, &created, &updated)
	if err == nil {
		if existing.Checksum != m.Checksum {
			return m, false, apperr.New(apperr.CodeConflict, "source key was already imported with different content")
		}
		existing.Status = domain.MaterialStatus(status)
		existing.CreatedAt, _ = parseTime(created)
		existing.UpdatedAt, _ = parseTime(updated)
		return existing, true, nil
	}
	if err != sql.ErrNoRows {
		return m, false, fmt.Errorf("check material idempotency: %w", err)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO materials(batch_id,source_key,title,source_uri,checksum,language,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, m.BatchID, m.SourceKey, m.Title, m.SourceURI, m.Checksum, m.Language, m.Status, formatTime(m.CreatedAt), formatTime(m.UpdatedAt))
	if err != nil {
		return m, false, apperr.Wrap(apperr.CodeConflict, "material conflicts with an existing source", err)
	}
	m.ID, _ = res.LastInsertId()
	if err = audit(ctx, tx, &actorID, requestID, "material.imported", "material", m.ID, "success", fmt.Sprintf(`{"method":%q,"path":%q}`, method, path), m.CreatedAt); err != nil {
		return m, false, fmt.Errorf("audit material import: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return m, false, fmt.Errorf("commit material import: %w", err)
	}
	return m, false, nil
}

func (s *Store) GetMaterial(ctx context.Context, id int64) (domain.Material, error) {
	var m domain.Material
	var status, created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT id,batch_id,source_key,title,source_uri,checksum,language,status,created_at,updated_at FROM materials WHERE id=?`, id).Scan(&m.ID, &m.BatchID, &m.SourceKey, &m.Title, &m.SourceURI, &m.Checksum, &m.Language, &status, &created, &updated)
	if err == sql.ErrNoRows {
		return m, apperr.New(apperr.CodeNotFound, "material not found")
	}
	if err != nil {
		return m, fmt.Errorf("get material: %w", err)
	}
	m.Status = domain.MaterialStatus(status)
	m.CreatedAt, _ = parseTime(created)
	m.UpdatedAt, _ = parseTime(updated)
	return m, nil
}

func (s *Store) CreateRightsGrant(ctx context.Context, g domain.RightsGrant, actorID int64, requestID string) (domain.RightsGrant, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return g, fmt.Errorf("begin rights grant: %w", err)
	}
	defer tx.Rollback()
	var status string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM materials WHERE id=?", g.MaterialID).Scan(&status); err == sql.ErrNoRows {
		return g, apperr.New(apperr.CodeNotFound, "material not found")
	}
	if err != nil {
		return g, fmt.Errorf("read material: %w", err)
	}
	if status != "active" {
		return g, apperr.New(apperr.CodeConflict, "isolated material cannot receive a grant")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO rights_grants(material_id,scope,valid_from,valid_until,status,granted_by,created_at) VALUES(?,?,?,?,?,?,?)`, g.MaterialID, g.Scope, formatTime(g.ValidFrom), formatTime(g.ValidUntil), g.Status, g.GrantedBy, formatTime(g.CreatedAt))
	if err != nil {
		return g, fmt.Errorf("create rights grant: %w", err)
	}
	g.ID, _ = res.LastInsertId()
	if err = audit(ctx, tx, &actorID, requestID, "rights.granted", "material", g.MaterialID, "success", fmt.Sprintf(`{"scope":%q}`, g.Scope), g.CreatedAt); err != nil {
		return g, fmt.Errorf("audit rights grant: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return g, fmt.Errorf("commit rights grant: %w", err)
	}
	return g, nil
}

func (s *Store) ActiveRightsGrant(ctx context.Context, materialID int64, scope string, at time.Time) (domain.RightsGrant, error) {
	var g domain.RightsGrant
	var from, until, created string
	err := s.db.QueryRowContext(ctx, `SELECT id,material_id,scope,valid_from,valid_until,status,granted_by,created_at FROM rights_grants WHERE material_id=? AND status='active' AND valid_from<=? AND valid_until>? AND (scope=? OR scope='all') ORDER BY valid_until DESC LIMIT 1`, materialID, formatTime(at), formatTime(at), scope).Scan(&g.ID, &g.MaterialID, &g.Scope, &from, &until, &g.Status, &g.GrantedBy, &created)
	if err == sql.ErrNoRows {
		return g, apperr.New(apperr.CodeForbidden, "no active rights grant covers this use")
	}
	if err != nil {
		return g, fmt.Errorf("find active rights grant: %w", err)
	}
	g.ValidFrom, _ = parseTime(from)
	g.ValidUntil, _ = parseTime(until)
	g.CreatedAt, _ = parseTime(created)
	return g, nil
}
