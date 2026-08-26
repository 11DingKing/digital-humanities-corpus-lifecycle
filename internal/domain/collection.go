package domain

import (
	"strings"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
)

type BatchStatus string

const (
	BatchDraft    BatchStatus = "draft"
	BatchOpen     BatchStatus = "open"
	BatchSealed   BatchStatus = "sealed"
	BatchArchived BatchStatus = "archived"
)

type CollectionBatch struct {
	ID                   int64
	Code, Title, Region  string
	Status               BatchStatus
	AnnotationQuota      int
	ResearchDeadline     time.Time
	Version              int64
	CreatedBy            int64
	CreatedAt, UpdatedAt time.Time
}

func NewBatch(code, title, region string, quota int, deadline time.Time, actor int64, now time.Time) (CollectionBatch, error) {
	code, title, region = strings.TrimSpace(code), strings.TrimSpace(title), strings.TrimSpace(region)
	if code == "" || title == "" || region == "" {
		return CollectionBatch{}, apperr.New(apperr.CodeInvalid, "code, title and region are required")
	}
	if quota < 1 {
		return CollectionBatch{}, apperr.New(apperr.CodeInvalid, "annotation quota must be positive")
	}
	if !deadline.After(now) {
		return CollectionBatch{}, apperr.New(apperr.CodeInvalid, "research deadline must be in the future")
	}
	return CollectionBatch{Code: code, Title: title, Region: region, Status: BatchDraft, AnnotationQuota: quota, ResearchDeadline: deadline.UTC(), Version: 1, CreatedBy: actor, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}, nil
}

func (b *CollectionBatch) Transition(next BatchStatus, now time.Time) error {
	allowed := map[BatchStatus]map[BatchStatus]bool{BatchDraft: {BatchOpen: true}, BatchOpen: {BatchSealed: true}, BatchSealed: {BatchArchived: true}}
	if !allowed[b.Status][next] {
		return apperr.New(apperr.CodeConflict, "illegal collection batch transition")
	}
	b.Status, b.Version, b.UpdatedAt = next, b.Version+1, now.UTC()
	return nil
}

type MaterialStatus string

const (
	MaterialActive    MaterialStatus = "active"
	MaterialIsolated  MaterialStatus = "isolated"
	MaterialWithdrawn MaterialStatus = "withdrawn"
)

type Material struct {
	ID, BatchID                                     int64
	SourceKey, Title, SourceURI, Checksum, Language string
	Status                                          MaterialStatus
	CreatedAt, UpdatedAt                            time.Time
}

func NewMaterial(batchID int64, sourceKey, title, uri, checksum, language string, now time.Time) (Material, error) {
	if batchID < 1 {
		return Material{}, apperr.New(apperr.CodeInvalid, "batch is required")
	}
	values := []*string{&sourceKey, &title, &uri, &checksum, &language}
	for _, v := range values {
		*v = strings.TrimSpace(*v)
		if *v == "" {
			return Material{}, apperr.New(apperr.CodeInvalid, "material fields are required")
		}
	}
	return Material{BatchID: batchID, SourceKey: sourceKey, Title: title, SourceURI: uri, Checksum: checksum, Language: language, Status: MaterialActive, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}, nil
}

type RightsGrant struct {
	ID, MaterialID        int64
	Scope                 string
	ValidFrom, ValidUntil time.Time
	Status                string
	GrantedBy             string
	CreatedAt             time.Time
}

func NewRightsGrant(materialID int64, scope, grantedBy string, from, until, now time.Time) (RightsGrant, error) {
	if materialID < 1 || strings.TrimSpace(scope) == "" || strings.TrimSpace(grantedBy) == "" {
		return RightsGrant{}, apperr.New(apperr.CodeInvalid, "grant identity, scope and grantor are required")
	}
	if !until.After(from) {
		return RightsGrant{}, apperr.New(apperr.CodeInvalid, "rights end must follow start")
	}
	return RightsGrant{MaterialID: materialID, Scope: strings.TrimSpace(scope), ValidFrom: from.UTC(), ValidUntil: until.UTC(), Status: "active", GrantedBy: strings.TrimSpace(grantedBy), CreatedAt: now.UTC()}, nil
}

func (g RightsGrant) Allows(at time.Time, scope string) bool {
	return g.Status == "active" && !at.Before(g.ValidFrom) && at.Before(g.ValidUntil) && (g.Scope == scope || g.Scope == "all")
}
