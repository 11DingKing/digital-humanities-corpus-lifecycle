package domain

import (
	"strings"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
)

type VersionStatus string

const (
	VersionDraft      VersionStatus = "draft"
	VersionFrozen     VersionStatus = "frozen"
	VersionSuperseded VersionStatus = "superseded"
	VersionIsolated   VersionStatus = "isolated"
)

type TextVersion struct {
	ID, MaterialID       int64
	VersionNo            int
	Content, ContentHash string
	ParentID             *int64
	Status               VersionStatus
	CreatedBy            int64
	CreatedAt            time.Time
}

func NewTextVersion(materialID int64, versionNo int, content, hash string, parent *int64, actor int64, now time.Time) (TextVersion, error) {
	if materialID < 1 || versionNo < 1 || strings.TrimSpace(content) == "" || strings.TrimSpace(hash) == "" {
		return TextVersion{}, apperr.New(apperr.CodeInvalid, "valid text version content is required")
	}
	return TextVersion{MaterialID: materialID, VersionNo: versionNo, Content: content, ContentHash: hash, ParentID: parent, Status: VersionDraft, CreatedBy: actor, CreatedAt: now.UTC()}, nil
}

func (v *TextVersion) Freeze() error {
	if v.Status != VersionDraft {
		return apperr.New(apperr.CodeConflict, "only draft versions can be frozen")
	}
	v.Status = VersionFrozen
	return nil
}
func (v *TextVersion) Isolate() error {
	if v.Status == VersionSuperseded {
		return apperr.New(apperr.CodeConflict, "superseded version cannot be isolated")
	}
	v.Status = VersionIsolated
	return nil
}

type AssignmentStatus string

const (
	AssignmentAssigned   AssignmentStatus = "assigned"
	AssignmentInProgress AssignmentStatus = "in_progress"
	AssignmentSubmitted  AssignmentStatus = "submitted"
	AssignmentConflicted AssignmentStatus = "conflicted"
	AssignmentAccepted   AssignmentStatus = "accepted"
	AssignmentRejected   AssignmentStatus = "rejected"
)

type Assignment struct {
	ID, VersionID, AnnotatorID int64
	Layer                      string
	Status                     AssignmentStatus
	DueAt                      time.Time
	LockVersion                int64
	CreatedAt, UpdatedAt       time.Time
}

func NewAssignment(versionID, annotatorID int64, layer string, due, now time.Time) (Assignment, error) {
	if versionID < 1 || annotatorID < 1 || strings.TrimSpace(layer) == "" {
		return Assignment{}, apperr.New(apperr.CodeInvalid, "version, annotator and layer are required")
	}
	if !due.After(now) {
		return Assignment{}, apperr.New(apperr.CodeInvalid, "assignment deadline must be in the future")
	}
	return Assignment{VersionID: versionID, AnnotatorID: annotatorID, Layer: strings.TrimSpace(layer), Status: AssignmentAssigned, DueAt: due.UTC(), LockVersion: 1, CreatedAt: now.UTC(), UpdatedAt: now.UTC()}, nil
}

func (a *Assignment) Transition(next AssignmentStatus, now time.Time) error {
	allowed := map[AssignmentStatus]map[AssignmentStatus]bool{AssignmentAssigned: {AssignmentInProgress: true}, AssignmentInProgress: {AssignmentSubmitted: true}, AssignmentSubmitted: {AssignmentAccepted: true, AssignmentRejected: true, AssignmentConflicted: true}, AssignmentConflicted: {AssignmentAccepted: true, AssignmentRejected: true}}
	if !allowed[a.Status][next] {
		return apperr.New(apperr.CodeConflict, "illegal annotation assignment transition")
	}
	if now.After(a.DueAt) && (next == AssignmentInProgress || next == AssignmentSubmitted) {
		return apperr.New(apperr.CodeExpired, "annotation deadline has passed")
	}
	a.Status = next
	a.LockVersion++
	a.UpdatedAt = now.UTC()
	return nil
}

type Annotation struct {
	ID, AssignmentID   int64
	SpanStart, SpanEnd int
	Label, Value       string
	Revision           int
	CreatedAt          time.Time
}

func NewAnnotation(assignmentID int64, start, end int, label, value string, revision int, now time.Time) (Annotation, error) {
	if assignmentID < 1 || start < 0 || end <= start || strings.TrimSpace(label) == "" || strings.TrimSpace(value) == "" || revision < 1 {
		return Annotation{}, apperr.New(apperr.CodeInvalid, "invalid annotation span or value")
	}
	return Annotation{AssignmentID: assignmentID, SpanStart: start, SpanEnd: end, Label: strings.TrimSpace(label), Value: strings.TrimSpace(value), Revision: revision, CreatedAt: now.UTC()}, nil
}

type ReviewDecision struct {
	ID, AssignmentID, ReviewerID int64
	Decision, Rationale          string
	CreatedAt                    time.Time
}
