package repository

import (
	"context"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

type Store interface {
	Ping(context.Context) error
	Close() error
	CreateUser(context.Context, domain.User) (domain.User, error)
	FindUserByEmail(context.Context, string) (domain.User, error)
	CreateSession(context.Context, domain.Session) (domain.Session, error)
	ResolveSession(context.Context, string, time.Time) (domain.Principal, error)
	RevokeSession(context.Context, int64, time.Time) error
	CreateBatch(context.Context, domain.CollectionBatch, string) (domain.CollectionBatch, error)
	GetBatch(context.Context, int64) (domain.CollectionBatch, error)
	TransitionBatch(context.Context, int64, int64, domain.BatchStatus, time.Time, int64, string) error
	ImportMaterial(context.Context, domain.Material, string, string, int64, string) (domain.Material, bool, error)
	GetMaterial(context.Context, int64) (domain.Material, error)
	CreateRightsGrant(context.Context, domain.RightsGrant, int64, string) (domain.RightsGrant, error)
	ActiveRightsGrant(context.Context, int64, string, time.Time) (domain.RightsGrant, error)
	CreateTextVersion(context.Context, domain.TextVersion, int64, string) (domain.TextVersion, error)
	FreezeVersion(context.Context, int64, int64, time.Time, int64, string) error
	GetVersion(context.Context, int64) (domain.TextVersion, error)
	CreateAssignment(context.Context, domain.Assignment, int64, string) (domain.Assignment, error)
	GetAssignment(context.Context, int64) (domain.Assignment, error)
	SubmitAnnotations(context.Context, domain.Assignment, []domain.Annotation, int64, int64, string) error
	ReviewAssignment(context.Context, domain.Assignment, domain.ReviewDecision, string) error
	CountOpenAssignments(context.Context, int64) (int, error)
	CreateJob(context.Context, domain.ComputeJob, int64, string) (domain.ComputeJob, error)
	ClaimJob(context.Context, string, time.Time, time.Time) (domain.ComputeJob, error)
	SaveJobCheckpoint(context.Context, domain.ComputeJob, string) error
	CompleteJob(context.Context, domain.ComputeJob, string) error
	FailJob(context.Context, domain.ComputeJob, string) error
	RecoverExpiredJobs(context.Context, time.Time) (int, error)
	GetJob(context.Context, int64) (domain.ComputeJob, error)
	CreateFinding(context.Context, domain.ResearchFinding, int64, string) (domain.ResearchFinding, error)
	PublishFinding(context.Context, domain.ResearchFinding, string) error
	WithdrawFindingCascade(context.Context, int64, string, int64, string, time.Time) (int, error)
	GetFinding(context.Context, int64) (domain.ResearchFinding, error)
	ListAudit(context.Context, string, int64, int) ([]AuditEvent, error)
}

type AuditEvent struct {
	ID                            int64
	ActorID                       *int64
	RequestID, Action, ObjectType string
	ObjectID                      int64
	Result, DetailsJSON           string
	CreatedAt                     time.Time
}
