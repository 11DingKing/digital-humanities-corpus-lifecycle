package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/migrations"
	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("database path is required")
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}
	dsn := path
	if path == ":memory:" {
		dsn = "file:corpus?mode=memory&cache=shared"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db}
	if _, err = db.ExecContext(ctx, "PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000;"); err != nil {
		s.Close()
		return nil, fmt.Errorf("configure sqlite: %w", err)
	}
	if err = s.migrate(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, checksum TEXT NOT NULL, applied_at TEXT NOT NULL)"); err != nil {
		return fmt.Errorf("prepare migration ledger: %w", err)
	}
	sum := sha256.Sum256([]byte(migrations.InitialSQL))
	checksum := hex.EncodeToString(sum[:])
	var existing string
	err := s.db.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE version=1").Scan(&existing)
	if err == nil {
		if existing != checksum {
			return fmt.Errorf("migration 1 checksum conflict")
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return fmt.Errorf("read migration ledger: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, migrations.InitialSQL); err != nil {
		return fmt.Errorf("apply migration 1: %w", err)
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO schema_migrations(version,checksum,applied_at) VALUES(1,?,?)", checksum, formatTime(time.Now().UTC())); err != nil {
		return fmt.Errorf("record migration 1: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit migration 1: %w", err)
	}
	return nil
}

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }
func (s *Store) Close() error                   { return s.db.Close() }
func formatTime(t time.Time) string             { return t.UTC().Format(time.RFC3339Nano) }
func parseTime(raw string) (time.Time, error)   { return time.Parse(time.RFC3339Nano, raw) }
func nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

func audit(ctx context.Context, tx *sql.Tx, actor *int64, requestID, action, objectType string, objectID int64, result, details string, now time.Time) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO audit_events(actor_id,request_id,action,object_type,object_id,result,details_json,created_at) VALUES(?,?,?,?,?,?,?,?)", actor, requestID, action, objectType, objectID, result, details, formatTime(now))
	return err
}

func translate(err error, operation string) error {
	if err == sql.ErrNoRows {
		return fmt.Errorf("%s: not found", operation)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}
