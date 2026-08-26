package domain

import (
	"strings"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
)

type Role string

const (
	RoleArchivist      Role = "archivist"
	RoleResearcher     Role = "researcher"
	RoleAnnotator      Role = "annotator"
	RoleEthicsReviewer Role = "ethics_reviewer"
)

func (r Role) Valid() bool {
	switch r {
	case RoleArchivist, RoleResearcher, RoleAnnotator, RoleEthicsReviewer:
		return true
	}
	return false
}

type User struct {
	ID           int64
	Email        string
	DisplayName  string
	Role         Role
	PasswordHash string
	DisabledAt   *time.Time
	CreatedAt    time.Time
}

func NewUser(email, displayName string, role Role, hash string, now time.Time) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)
	if email == "" || !strings.Contains(email, "@") {
		return User{}, apperr.New(apperr.CodeInvalid, "valid email is required")
	}
	if displayName == "" {
		return User{}, apperr.New(apperr.CodeInvalid, "display name is required")
	}
	if !role.Valid() {
		return User{}, apperr.New(apperr.CodeInvalid, "unsupported role")
	}
	if hash == "" {
		return User{}, apperr.New(apperr.CodeInvalid, "password hash is required")
	}
	return User{Email: email, DisplayName: displayName, Role: role, PasswordHash: hash, CreatedAt: now.UTC()}, nil
}

type Session struct {
	ID        int64
	TokenHash string
	UserID    int64
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

func (s Session) Active(now time.Time) bool { return s.RevokedAt == nil && now.Before(s.ExpiresAt) }

type Principal struct {
	UserID    int64
	Email     string
	Role      Role
	SessionID int64
}

func RequireRole(p Principal, roles ...Role) error {
	for _, role := range roles {
		if p.Role == role {
			return nil
		}
	}
	return apperr.New(apperr.CodeForbidden, "role is not allowed for this operation")
}
