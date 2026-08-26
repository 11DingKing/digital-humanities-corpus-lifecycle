package domain

import (
	"strings"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
)

type JobState string

const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = "running"
	JobRetryWait JobState = "retry_wait"
	JobSucceeded JobState = "succeeded"
	JobFailed    JobState = "failed"
	JobCancelled JobState = "cancelled"
)

type ComputeJob struct {
	ID, VersionID             int64
	Algorithm, ParametersJSON string
	State                     JobState
	Attempts, MaxAttempts     int
	LeaseOwner                *string
	LeaseUntil                *time.Time
	Checkpoint                string
	ResultJSON                *string
	LastError                 *string
	NextAttemptAt             time.Time
	LockVersion               int64
	CreatedBy                 int64
	CreatedAt, UpdatedAt      time.Time
}

func NewComputeJob(versionID int64, algorithm, parameters string, maxAttempts int, actor int64, now time.Time) (ComputeJob, error) {
	if versionID < 1 || strings.TrimSpace(algorithm) == "" || strings.TrimSpace(parameters) == "" {
		return ComputeJob{}, apperr.New(apperr.CodeInvalid, "job version, algorithm and parameters are required")
	}
	if maxAttempts < 1 {
		return ComputeJob{}, apperr.New(apperr.CodeInvalid, "max attempts must be positive")
	}
	return ComputeJob{VersionID: versionID, Algorithm: strings.TrimSpace(algorithm), ParametersJSON: parameters, State: JobQueued, MaxAttempts: maxAttempts, NextAttemptAt: now.UTC(), LockVersion: 1, CreatedBy: actor, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}, nil
}

func (j *ComputeJob) Claim(owner string, until, now time.Time) error {
	if strings.TrimSpace(owner) == "" || !until.After(now) {
		return apperr.New(apperr.CodeInvalid, "valid lease is required")
	}
	if j.State != JobQueued && j.State != JobRetryWait {
		return apperr.New(apperr.CodeConflict, "job is not claimable")
	}
	if now.Before(j.NextAttemptAt) {
		return apperr.New(apperr.CodeConflict, "job retry window is not open")
	}
	j.State = JobRunning
	j.Attempts++
	j.LeaseOwner = &owner
	u := until.UTC()
	j.LeaseUntil = &u
	j.LockVersion++
	j.UpdatedAt = now.UTC()
	return nil
}

func (j *ComputeJob) SaveCheckpoint(owner, value string, now time.Time) error {
	if err := j.validateLease(owner, now); err != nil {
		return err
	}
	j.Checkpoint = value
	j.LockVersion++
	j.UpdatedAt = now.UTC()
	return nil
}

func (j *ComputeJob) validateLease(owner string, now time.Time) error {
	if j.State != JobRunning || j.LeaseOwner == nil || *j.LeaseOwner != owner || j.LeaseUntil == nil || !now.Before(*j.LeaseUntil) {
		return apperr.New(apperr.CodeConflict, "worker does not hold an active lease")
	}
	return nil
}

func (j *ComputeJob) Complete(owner, result string, now time.Time) error {
	if err := j.validateLease(owner, now); err != nil {
		return err
	}
	j.State = JobSucceeded
	j.ResultJSON = &result
	j.LeaseOwner = nil
	j.LeaseUntil = nil
	j.LockVersion++
	j.UpdatedAt = now.UTC()
	return nil
}

func (j *ComputeJob) Fail(owner string, cause error, backoff time.Duration, now time.Time) error {
	if j.State != JobRunning || j.LeaseOwner == nil || *j.LeaseOwner != owner {
		return apperr.New(apperr.CodeConflict, "worker does not own job")
	}
	message := "analysis failed"
	if cause != nil {
		message = cause.Error()
	}
	j.LastError = &message
	j.LeaseOwner = nil
	j.LeaseUntil = nil
	if j.Attempts >= j.MaxAttempts {
		j.State = JobFailed
	} else {
		j.State = JobRetryWait
		j.NextAttemptAt = now.Add(backoff).UTC()
	}
	j.LockVersion++
	j.UpdatedAt = now.UTC()
	return nil
}

func (j *ComputeJob) WithdrawSource(reason string, now time.Time) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return apperr.New(apperr.CodeInvalid, "withdrawal reason is required")
	}
	message := "source withdrawn: " + reason
	j.LastError = &message
	j.LeaseOwner = nil
	j.LeaseUntil = nil
	j.LockVersion++
	j.UpdatedAt = now.UTC()
	return nil
}

type FindingStatus string

const (
	FindingDraft     FindingStatus = "draft"
	FindingPublished FindingStatus = "published"
	FindingWithdrawn FindingStatus = "withdrawn"
)

type ResearchFinding struct {
	ID, JobID                                  int64
	Title, ClaimText, CitationKey, LineageJSON string
	Status                                     FindingStatus
	WithdrawalReason                           *string
	Version                                    int64
	CreatedBy                                  int64
	CreatedAt, UpdatedAt                       time.Time
}

func NewFinding(jobID int64, title, claim, citation, lineage string, actor int64, now time.Time) (ResearchFinding, error) {
	if jobID < 1 || strings.TrimSpace(title) == "" || strings.TrimSpace(claim) == "" || strings.TrimSpace(citation) == "" || strings.TrimSpace(lineage) == "" {
		return ResearchFinding{}, apperr.New(apperr.CodeInvalid, "complete finding provenance is required")
	}
	return ResearchFinding{JobID: jobID, Title: strings.TrimSpace(title), ClaimText: strings.TrimSpace(claim), CitationKey: strings.TrimSpace(citation), LineageJSON: lineage, Status: FindingDraft, Version: 1, CreatedBy: actor, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}, nil
}
func (f *ResearchFinding) Publish(now time.Time) error {
	if f.Status != FindingDraft {
		return apperr.New(apperr.CodeConflict, "only draft findings can be published")
	}
	f.Status = FindingPublished
	f.Version++
	f.UpdatedAt = now.UTC()
	return nil
}
func (f *ResearchFinding) Withdraw(reason string, now time.Time) error {
	if f.Status != FindingPublished {
		return apperr.New(apperr.CodeConflict, "only published findings can be withdrawn")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return apperr.New(apperr.CodeInvalid, "withdrawal reason is required")
	}
	f.Status = FindingWithdrawn
	f.WithdrawalReason = &reason
	f.Version++
	f.UpdatedAt = now.UTC()
	return nil
}
