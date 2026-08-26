package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

func (s *Store) CreateTextVersion(ctx context.Context, v domain.TextVersion, actorID int64, requestID string) (domain.TextVersion, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return v, fmt.Errorf("begin text version: %w", err)
	}
	defer tx.Rollback()
	var materialStatus string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM materials WHERE id=?", v.MaterialID).Scan(&materialStatus); err == sql.ErrNoRows {
		return v, apperr.New(apperr.CodeNotFound, "material not found")
	}
	if err != nil {
		return v, fmt.Errorf("read material status: %w", err)
	}
	if materialStatus != "active" {
		return v, apperr.New(apperr.CodeConflict, "material is isolated")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO text_versions(material_id,version_no,content,content_hash,parent_id,status,created_by,created_at) VALUES(?,?,?,?,?,?,?,?)`, v.MaterialID, v.VersionNo, v.Content, v.ContentHash, v.ParentID, v.Status, v.CreatedBy, formatTime(v.CreatedAt))
	if err != nil {
		return v, apperr.Wrap(apperr.CodeConflict, "text version already exists", err)
	}
	v.ID, _ = res.LastInsertId()
	if err = audit(ctx, tx, &actorID, requestID, "version.created", "text_version", v.ID, "success", fmt.Sprintf(`{"version":%d}`, v.VersionNo), v.CreatedAt); err != nil {
		return v, fmt.Errorf("audit version creation: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return v, fmt.Errorf("commit version creation: %w", err)
	}
	return v, nil
}

func (s *Store) FreezeVersion(ctx context.Context, id, materialID int64, now time.Time, actorID int64, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin freeze version: %w", err)
	}
	defer tx.Rollback()
	var current string
	if err = tx.QueryRowContext(ctx, "SELECT status FROM text_versions WHERE id=? AND material_id=?", id, materialID).Scan(&current); err == sql.ErrNoRows {
		return apperr.New(apperr.CodeNotFound, "text version not found")
	}
	if err != nil {
		return fmt.Errorf("read version state: %w", err)
	}
	v := domain.TextVersion{Status: domain.VersionStatus(current)}
	if err = v.Freeze(); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE text_versions SET status='superseded' WHERE material_id=? AND status='frozen' AND id<>?", materialID, id); err != nil {
		return fmt.Errorf("supersede old versions: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE text_versions SET status='frozen' WHERE id=?", id); err != nil {
		return fmt.Errorf("freeze version: %w", err)
	}
	if err = audit(ctx, tx, &actorID, requestID, "version.frozen", "text_version", id, "success", `{"status":"frozen"}`, now); err != nil {
		return fmt.Errorf("audit version freeze: %w", err)
	}
	return tx.Commit()
}

func (s *Store) GetVersion(ctx context.Context, id int64) (domain.TextVersion, error) {
	var v domain.TextVersion
	var parent sql.NullInt64
	var status, created string
	err := s.db.QueryRowContext(ctx, `SELECT id,material_id,version_no,content,content_hash,parent_id,status,created_by,created_at FROM text_versions WHERE id=?`, id).Scan(&v.ID, &v.MaterialID, &v.VersionNo, &v.Content, &v.ContentHash, &parent, &status, &v.CreatedBy, &created)
	if err == sql.ErrNoRows {
		return v, apperr.New(apperr.CodeNotFound, "text version not found")
	}
	if err != nil {
		return v, fmt.Errorf("get version: %w", err)
	}
	if parent.Valid {
		v.ParentID = &parent.Int64
	}
	v.Status = domain.VersionStatus(status)
	v.CreatedAt, _ = parseTime(created)
	return v, nil
}

func (s *Store) CreateAssignment(ctx context.Context, a domain.Assignment, actorID int64, requestID string) (domain.Assignment, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return a, fmt.Errorf("begin assignment: %w", err)
	}
	defer tx.Rollback()
	var versionStatus string
	var quota, open int
	err = tx.QueryRowContext(ctx, `SELECT v.status,b.annotation_quota,(SELECT COUNT(*) FROM annotation_assignments aa JOIN text_versions vv ON vv.id=aa.version_id JOIN materials mm ON mm.id=vv.material_id WHERE mm.batch_id=b.id AND aa.status IN ('assigned','in_progress')) FROM text_versions v JOIN materials m ON m.id=v.material_id JOIN collection_batches b ON b.id=m.batch_id WHERE v.id=?`, a.VersionID).Scan(&versionStatus, &quota, &open)
	if err == sql.ErrNoRows {
		return a, apperr.New(apperr.CodeNotFound, "text version not found")
	}
	if err != nil {
		return a, fmt.Errorf("read assignment eligibility: %w", err)
	}
	if versionStatus != "frozen" {
		return a, apperr.New(apperr.CodeConflict, "annotations require a frozen text version")
	}
	if open >= quota {
		return a, apperr.New(apperr.CodeConflict, "annotation quota is exhausted")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO annotation_assignments(version_id,annotator_id,layer,status,due_at,lock_version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, a.VersionID, a.AnnotatorID, a.Layer, a.Status, formatTime(a.DueAt), a.LockVersion, formatTime(a.CreatedAt), formatTime(a.UpdatedAt))
	if err != nil {
		return a, apperr.Wrap(apperr.CodeConflict, "annotation assignment already exists", err)
	}
	a.ID, _ = res.LastInsertId()
	if err = audit(ctx, tx, &actorID, requestID, "assignment.created", "annotation_assignment", a.ID, "success", fmt.Sprintf(`{"layer":%q}`, a.Layer), a.CreatedAt); err != nil {
		return a, fmt.Errorf("audit assignment: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return a, fmt.Errorf("commit assignment: %w", err)
	}
	return a, nil
}

func (s *Store) GetAssignment(ctx context.Context, id int64) (domain.Assignment, error) {
	var a domain.Assignment
	var status, due, created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT id,version_id,annotator_id,layer,status,due_at,lock_version,created_at,updated_at FROM annotation_assignments WHERE id=?`, id).Scan(&a.ID, &a.VersionID, &a.AnnotatorID, &a.Layer, &status, &due, &a.LockVersion, &created, &updated)
	if err == sql.ErrNoRows {
		return a, apperr.New(apperr.CodeNotFound, "assignment not found")
	}
	if err != nil {
		return a, fmt.Errorf("get assignment: %w", err)
	}
	a.Status = domain.AssignmentStatus(status)
	a.DueAt, _ = parseTime(due)
	a.CreatedAt, _ = parseTime(created)
	a.UpdatedAt, _ = parseTime(updated)
	return a, nil
}

func (s *Store) SubmitAnnotations(ctx context.Context, a domain.Assignment, items []domain.Annotation, expectedVersion, actorID int64, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin annotation submission: %w", err)
	}
	defer tx.Rollback()
	for _, item := range items {
		if _, err = tx.ExecContext(ctx, `INSERT INTO annotations(assignment_id,span_start,span_end,label,value,revision,created_at) VALUES(?,?,?,?,?,?,?)`, item.AssignmentID, item.SpanStart, item.SpanEnd, item.Label, item.Value, item.Revision, formatTime(item.CreatedAt)); err != nil {
			return fmt.Errorf("insert annotation: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx, "UPDATE annotation_assignments SET status=?,lock_version=?,updated_at=? WHERE id=? AND lock_version=?", a.Status, a.LockVersion, formatTime(a.UpdatedAt), a.ID, expectedVersion)
	if err != nil {
		return fmt.Errorf("submit assignment: %w", err)
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return apperr.New(apperr.CodeConflict, "assignment was changed concurrently")
	}
	if err = audit(ctx, tx, &actorID, requestID, "annotations.submitted", "annotation_assignment", a.ID, "success", fmt.Sprintf(`{"count":%d}`, len(items)), a.UpdatedAt); err != nil {
		return fmt.Errorf("audit annotation submission: %w", err)
	}
	return tx.Commit()
}

func (s *Store) ReviewAssignment(ctx context.Context, a domain.Assignment, d domain.ReviewDecision, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin review: %w", err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO review_decisions(assignment_id,reviewer_id,decision,rationale,created_at) VALUES(?,?,?,?,?)`, d.AssignmentID, d.ReviewerID, d.Decision, d.Rationale, formatTime(d.CreatedAt)); err != nil {
		return fmt.Errorf("record review: %w", err)
	}
	res, err := tx.ExecContext(ctx, "UPDATE annotation_assignments SET status=?,lock_version=lock_version+1,updated_at=? WHERE id=? AND lock_version=?", a.Status, formatTime(a.UpdatedAt), a.ID, a.LockVersion-1)
	if err != nil {
		return fmt.Errorf("update assignment review state: %w", err)
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return apperr.New(apperr.CodeConflict, "assignment was changed concurrently")
	}
	if err = audit(ctx, tx, &d.ReviewerID, requestID, "assignment.reviewed", "annotation_assignment", a.ID, "success", fmt.Sprintf(`{"decision":%q}`, d.Decision), d.CreatedAt); err != nil {
		return fmt.Errorf("audit review: %w", err)
	}
	return tx.Commit()
}

func (s *Store) CountOpenAssignments(ctx context.Context, batchID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM annotation_assignments a JOIN text_versions v ON v.id=a.version_id JOIN materials m ON m.id=v.material_id WHERE m.batch_id=? AND a.status IN ('assigned','in_progress')`, batchID).Scan(&n)
	return n, err
}
