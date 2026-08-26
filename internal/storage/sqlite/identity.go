package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

func (s *Store) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	result, err := s.db.ExecContext(ctx, "INSERT INTO users(email,display_name,role,password_hash,disabled_at,created_at) VALUES(?,?,?,?,?,?)", u.Email, u.DisplayName, u.Role, u.PasswordHash, nullableTime(u.DisabledAt), formatTime(u.CreatedAt))
	if err != nil {
		return domain.User{}, apperr.Wrap(apperr.CodeConflict, "user already exists", err)
	}
	u.ID, _ = result.LastInsertId()
	return u, nil
}

func (s *Store) FindUserByEmail(ctx context.Context, email string) (domain.User, error) {
	var u domain.User
	var role string
	var disabled sql.NullString
	var created string
	err := s.db.QueryRowContext(ctx, "SELECT id,email,display_name,role,password_hash,disabled_at,created_at FROM users WHERE email=?", email).Scan(&u.ID, &u.Email, &u.DisplayName, &role, &u.PasswordHash, &disabled, &created)
	if err == sql.ErrNoRows {
		return domain.User{}, apperr.New(apperr.CodeUnauthenticated, "invalid credentials")
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("find user: %w", err)
	}
	u.Role = domain.Role(role)
	u.CreatedAt, _ = parseTime(created)
	if disabled.Valid {
		v, _ := parseTime(disabled.String)
		u.DisabledAt = &v
	}
	return u, nil
}

func (s *Store) CreateSession(ctx context.Context, v domain.Session) (domain.Session, error) {
	result, err := s.db.ExecContext(ctx, "INSERT INTO sessions(token_hash,user_id,expires_at,revoked_at,created_at) VALUES(?,?,?,?,?)", v.TokenHash, v.UserID, formatTime(v.ExpiresAt), nullableTime(v.RevokedAt), formatTime(v.CreatedAt))
	if err != nil {
		return domain.Session{}, fmt.Errorf("create session: %w", err)
	}
	v.ID, _ = result.LastInsertId()
	return v, nil
}

func (s *Store) ResolveSession(ctx context.Context, hash string, now time.Time) (domain.Principal, error) {
	var p domain.Principal
	var role string
	var expires string
	var revoked, disabled sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT s.id,u.id,u.email,u.role,s.expires_at,s.revoked_at,u.disabled_at FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=?`, hash).Scan(&p.SessionID, &p.UserID, &p.Email, &role, &expires, &revoked, &disabled)
	if err == sql.ErrNoRows {
		return domain.Principal{}, apperr.New(apperr.CodeUnauthenticated, "unknown session")
	}
	if err != nil {
		return domain.Principal{}, fmt.Errorf("resolve session: %w", err)
	}
	exp, _ := parseTime(expires)
	if revoked.Valid || disabled.Valid || !now.Before(exp) {
		return domain.Principal{}, apperr.New(apperr.CodeUnauthenticated, "session is revoked or expired")
	}
	p.Role = domain.Role(role)
	return p, nil
}

func (s *Store) RevokeSession(ctx context.Context, id int64, now time.Time) error {
	result, err := s.db.ExecContext(ctx, "UPDATE sessions SET revoked_at=? WHERE id=? AND revoked_at IS NULL", formatTime(now), id)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return apperr.New(apperr.CodeUnauthenticated, "session is already inactive")
	}
	return nil
}
