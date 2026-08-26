package service

import (
	"context"
	"strings"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/auth"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
)

type IdentityService struct {
	store repository.Store
	clock clock.Clock
	ttl   time.Duration
}

func NewIdentity(store repository.Store, c clock.Clock, ttl time.Duration) *IdentityService {
	return &IdentityService{store: store, clock: c, ttl: ttl}
}

func (s *IdentityService) Register(ctx context.Context, email, name, password string, role domain.Role) (domain.User, error) {
	hash, err := auth.HashPassword(password)
	if err != nil {
		return domain.User{}, apperr.Wrap(apperr.CodeInvalid, "password does not meet policy", err)
	}
	u, err := domain.NewUser(email, name, role, hash, s.clock.Now())
	if err != nil {
		return u, err
	}
	return s.store.CreateUser(ctx, u)
}

type LoginResult struct {
	Token     string      `json:"token"`
	ExpiresAt time.Time   `json:"expires_at"`
	User      domain.User `json:"user"`
}

func (s *IdentityService) Login(ctx context.Context, email, password string) (LoginResult, error) {
	u, err := s.store.FindUserByEmail(ctx, strings.ToLower(strings.TrimSpace(email)))
	if err != nil {
		return LoginResult{}, err
	}
	if u.DisabledAt != nil || !auth.VerifyPassword(u.PasswordHash, password) {
		return LoginResult{}, apperr.New(apperr.CodeUnauthenticated, "invalid credentials")
	}
	plain, hash, err := auth.NewToken()
	if err != nil {
		return LoginResult{}, apperr.Wrap(apperr.CodeInternal, "could not create session", err)
	}
	now := s.clock.Now()
	session := domain.Session{TokenHash: hash, UserID: u.ID, ExpiresAt: now.Add(s.ttl), CreatedAt: now}
	session, err = s.store.CreateSession(ctx, session)
	if err != nil {
		return LoginResult{}, err
	}
	u.PasswordHash = ""
	return LoginResult{Token: plain, ExpiresAt: session.ExpiresAt, User: u}, nil
}
func (s *IdentityService) Authenticate(ctx context.Context, token string) (domain.Principal, error) {
	if strings.TrimSpace(token) == "" {
		return domain.Principal{}, apperr.New(apperr.CodeUnauthenticated, "bearer token is required")
	}
	return s.store.ResolveSession(ctx, auth.HashToken(token), s.clock.Now())
}
func (s *IdentityService) Logout(ctx context.Context, p domain.Principal) error {
	return s.store.RevokeSession(ctx, p.SessionID, s.clock.Now())
}
