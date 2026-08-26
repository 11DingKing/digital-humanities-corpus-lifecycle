package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

func (s *Store) CreateJob(ctx context.Context, j domain.ComputeJob, actorID int64, requestID string) (domain.ComputeJob, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return j, fmt.Errorf("begin create job: %w", err)
	}
	defer tx.Rollback()
	var versionStatus string
	var materialID int64
	if err = tx.QueryRowContext(ctx, `SELECT v.status,v.material_id FROM text_versions v WHERE v.id=?`, j.VersionID).Scan(&versionStatus, &materialID); err == sql.ErrNoRows {
		return j, apperr.New(apperr.CodeNotFound, "text version not found")
	}
	if err != nil {
		return j, fmt.Errorf("read job version: %w", err)
	}
	if versionStatus != "frozen" {
		return j, apperr.New(apperr.CodeConflict, "analysis requires a frozen version")
	}
	var accepted int
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM annotation_assignments WHERE version_id=? AND status='accepted'`, j.VersionID).Scan(&accepted); err != nil {
		return j, fmt.Errorf("count accepted annotations: %w", err)
	}
	if accepted == 0 {
		return j, apperr.New(apperr.CodeConflict, "analysis requires accepted annotation work")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO compute_jobs(version_id,algorithm,parameters_json,state,attempts,max_attempts,lease_owner,lease_until,checkpoint,result_json,last_error,next_attempt_at,lock_version,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, j.VersionID, j.Algorithm, j.ParametersJSON, j.State, j.Attempts, j.MaxAttempts, nil, nil, j.Checkpoint, nil, nil, formatTime(j.NextAttemptAt), j.LockVersion, j.CreatedBy, formatTime(j.CreatedAt), formatTime(j.UpdatedAt))
	if err != nil {
		return j, fmt.Errorf("insert job: %w", err)
	}
	j.ID, _ = res.LastInsertId()
	if err = audit(ctx, tx, &actorID, requestID, "job.queued", "compute_job", j.ID, "success", fmt.Sprintf(`{"algorithm":%q,"material_id":%d}`, j.Algorithm, materialID), j.CreatedAt); err != nil {
		return j, fmt.Errorf("audit job: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return j, fmt.Errorf("commit job: %w", err)
	}
	return j, nil
}

func (s *Store) ClaimJob(ctx context.Context, owner string, leaseUntil, now time.Time) (domain.ComputeJob, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ComputeJob{}, fmt.Errorf("begin job claim: %w", err)
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT id,version_id,algorithm,parameters_json,state,attempts,max_attempts,lease_owner,lease_until,checkpoint,result_json,last_error,next_attempt_at,lock_version,created_by,created_at,updated_at FROM compute_jobs WHERE ((state IN ('queued','retry_wait') AND next_attempt_at<=?) OR (state='running' AND lease_until<=?)) ORDER BY next_attempt_at,id LIMIT 1`, formatTime(now), formatTime(now))
	j, err := scanJob(row)
	if err == sql.ErrNoRows {
		return j, apperr.New(apperr.CodeNotFound, "no claimable analysis job")
	}
	if err != nil {
		return j, fmt.Errorf("select claimable job: %w", err)
	}
	if j.State == domain.JobRunning {
		j.State = domain.JobRetryWait
		j.LeaseOwner = nil
		j.LeaseUntil = nil
	}
	if err = j.Claim(owner, leaseUntil, now); err != nil {
		return j, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE compute_jobs SET state=?,attempts=?,lease_owner=?,lease_until=?,lock_version=?,updated_at=? WHERE id=? AND lock_version=?`, j.State, j.Attempts, owner, formatTime(*j.LeaseUntil), j.LockVersion, formatTime(j.UpdatedAt), j.ID, j.LockVersion-1)
	if err != nil {
		return j, fmt.Errorf("claim job: %w", err)
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return j, apperr.New(apperr.CodeConflict, "analysis job was claimed concurrently")
	}
	if err = tx.Commit(); err != nil {
		return j, fmt.Errorf("commit claim: %w", err)
	}
	return j, nil
}

type scanner interface{ Scan(...any) error }

func scanJob(row scanner) (domain.ComputeJob, error) {
	var j domain.ComputeJob
	var state, next, created, updated string
	var owner, lease, result, last sql.NullString
	err := row.Scan(&j.ID, &j.VersionID, &j.Algorithm, &j.ParametersJSON, &state, &j.Attempts, &j.MaxAttempts, &owner, &lease, &j.Checkpoint, &result, &last, &next, &j.LockVersion, &j.CreatedBy, &created, &updated)
	if err != nil {
		return j, err
	}
	j.State = domain.JobState(state)
	j.NextAttemptAt, _ = parseTime(next)
	j.CreatedAt, _ = parseTime(created)
	j.UpdatedAt, _ = parseTime(updated)
	if owner.Valid {
		j.LeaseOwner = &owner.String
	}
	if lease.Valid {
		v, _ := parseTime(lease.String)
		j.LeaseUntil = &v
	}
	if result.Valid {
		j.ResultJSON = &result.String
	}
	if last.Valid {
		j.LastError = &last.String
	}
	return j, nil
}

func (s *Store) SaveJobCheckpoint(ctx context.Context, j domain.ComputeJob, requestID string) error {
	return s.updateJob(ctx, j, requestID, "job.checkpointed")
}
func (s *Store) CompleteJob(ctx context.Context, j domain.ComputeJob, requestID string) error {
	return s.updateJob(ctx, j, requestID, "job.succeeded")
}
func (s *Store) FailJob(ctx context.Context, j domain.ComputeJob, requestID string) error {
	return s.updateJob(ctx, j, requestID, "job.failed_or_retried")
}

func (s *Store) updateJob(ctx context.Context, j domain.ComputeJob, requestID, action string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin job update: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE compute_jobs SET state=?,attempts=?,lease_owner=?,lease_until=?,checkpoint=?,result_json=?,last_error=?,next_attempt_at=?,lock_version=?,updated_at=? WHERE id=? AND lock_version=?`, j.State, j.Attempts, j.LeaseOwner, nullableTime(j.LeaseUntil), j.Checkpoint, j.ResultJSON, j.LastError, formatTime(j.NextAttemptAt), j.LockVersion, formatTime(j.UpdatedAt), j.ID, j.LockVersion-1)
	if err != nil {
		return fmt.Errorf("update job: %w", err)
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return apperr.New(apperr.CodeConflict, "analysis job lease or version changed")
	}
	if err = audit(ctx, tx, nil, requestID, action, "compute_job", j.ID, "success", fmt.Sprintf(`{"state":%q,"attempts":%d}`, j.State, j.Attempts), j.UpdatedAt); err != nil {
		return fmt.Errorf("audit job update: %w", err)
	}
	return tx.Commit()
}

func (s *Store) RecoverExpiredJobs(ctx context.Context, now time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE compute_jobs SET state=CASE WHEN attempts>=max_attempts THEN 'failed' ELSE 'retry_wait' END,lease_owner=NULL,lease_until=NULL,next_attempt_at=?,lock_version=lock_version+1,updated_at=? WHERE state='running' AND lease_until<=?`, formatTime(now), formatTime(now), formatTime(now))
	if err != nil {
		return 0, fmt.Errorf("recover expired jobs: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
func (s *Store) GetJob(ctx context.Context, id int64) (domain.ComputeJob, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, `SELECT id,version_id,algorithm,parameters_json,state,attempts,max_attempts,lease_owner,lease_until,checkpoint,result_json,last_error,next_attempt_at,lock_version,created_by,created_at,updated_at FROM compute_jobs WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return j, apperr.New(apperr.CodeNotFound, "analysis job not found")
	}
	if err != nil {
		return j, fmt.Errorf("get job: %w", err)
	}
	return j, nil
}

func (s *Store) CreateFinding(ctx context.Context, f domain.ResearchFinding, actorID int64, requestID string) (domain.ResearchFinding, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return f, fmt.Errorf("begin finding: %w", err)
	}
	defer tx.Rollback()
	var state string
	if err = tx.QueryRowContext(ctx, "SELECT state FROM compute_jobs WHERE id=?", f.JobID).Scan(&state); err == sql.ErrNoRows {
		return f, apperr.New(apperr.CodeNotFound, "analysis job not found")
	}
	if err != nil {
		return f, fmt.Errorf("read job result: %w", err)
	}
	if state != "succeeded" {
		return f, apperr.New(apperr.CodeConflict, "finding requires a successful analysis job")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO research_findings(job_id,title,claim_text,citation_key,lineage_json,status,withdrawal_reason,version,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, f.JobID, f.Title, f.ClaimText, f.CitationKey, f.LineageJSON, f.Status, nil, f.Version, f.CreatedBy, formatTime(f.CreatedAt), formatTime(f.UpdatedAt))
	if err != nil {
		return f, apperr.Wrap(apperr.CodeConflict, "finding or citation key already exists", err)
	}
	f.ID, _ = res.LastInsertId()
	if err = audit(ctx, tx, &actorID, requestID, "finding.created", "research_finding", f.ID, "success", f.LineageJSON, f.CreatedAt); err != nil {
		return f, fmt.Errorf("audit finding: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return f, fmt.Errorf("commit finding: %w", err)
	}
	return f, nil
}

func (s *Store) PublishFinding(ctx context.Context, f domain.ResearchFinding, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE research_findings SET status=?,version=?,updated_at=? WHERE id=? AND version=?", f.Status, f.Version, formatTime(f.UpdatedAt), f.ID, f.Version-1)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return apperr.New(apperr.CodeConflict, "finding was changed concurrently")
	}
	if err = audit(ctx, tx, &f.CreatedBy, requestID, "finding.published", "research_finding", f.ID, "success", f.LineageJSON, f.UpdatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) WithdrawFindingCascade(ctx context.Context, materialID int64, reason string, actorID int64, requestID string, now time.Time) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id,version_id,algorithm,parameters_json,state,attempts,max_attempts,lease_owner,lease_until,checkpoint,result_json,last_error,next_attempt_at,lock_version,created_by,created_at,updated_at FROM compute_jobs WHERE state IN ('queued','retry_wait','running') AND version_id IN (SELECT id FROM text_versions WHERE material_id=?)`, materialID)
	if err != nil {
		return 0, err
	}
	jobs := []domain.ComputeJob{}
	for rows.Next() {
		job, scanErr := scanJob(rows)
		if scanErr != nil {
			rows.Close()
			return 0, scanErr
		}
		jobs = append(jobs, job)
	}
	if err = rows.Close(); err != nil {
		return 0, err
	}
	for _, job := range jobs {
		previous := job.LockVersion
		if err = job.WithdrawSource(reason, now); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE compute_jobs SET state=?,lease_owner=NULL,lease_until=NULL,last_error=?,lock_version=?,updated_at=? WHERE id=? AND lock_version=?`, job.State, job.LastError, job.LockVersion, formatTime(job.UpdatedAt), job.ID, previous); err != nil {
			return 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE materials SET status='isolated',updated_at=? WHERE id=?", formatTime(now), materialID); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE text_versions SET status='isolated' WHERE material_id=? AND status IN ('draft','frozen')", materialID); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE research_findings SET status='withdrawn',withdrawal_reason=?,version=version+1,updated_at=? WHERE status='published' AND job_id IN (SELECT j.id FROM compute_jobs j JOIN text_versions v ON v.id=j.version_id WHERE v.material_id=?)`, reason, formatTime(now), materialID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if err = audit(ctx, tx, &actorID, requestID, "material.isolated", "material", materialID, "success", fmt.Sprintf(`{"withdrawn_findings":%d}`, n), now); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return int(n), nil
}

func (s *Store) GetFinding(ctx context.Context, id int64) (domain.ResearchFinding, error) {
	var f domain.ResearchFinding
	var status, withdrawal sql.NullString
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT id,job_id,title,claim_text,citation_key,lineage_json,status,withdrawal_reason,version,created_by,created_at,updated_at FROM research_findings WHERE id=?`, id).Scan(&f.ID, &f.JobID, &f.Title, &f.ClaimText, &f.CitationKey, &f.LineageJSON, &status, &withdrawal, &f.Version, &f.CreatedBy, &created, &updated)
	if err == sql.ErrNoRows {
		return f, apperr.New(apperr.CodeNotFound, "finding not found")
	}
	if err != nil {
		return f, err
	}
	f.Status = domain.FindingStatus(status.String)
	if withdrawal.Valid {
		f.WithdrawalReason = &withdrawal.String
	}
	f.CreatedAt, _ = parseTime(created)
	f.UpdatedAt, _ = parseTime(updated)
	return f, nil
}
