package sqlite

import (
	"context"
	"fmt"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
)

func (s *Store) ListAudit(ctx context.Context, objectType string, objectID int64, limit int) ([]repository.AuditEvent, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,actor_id,request_id,action,object_type,object_id,result,details_json,created_at FROM audit_events WHERE object_type=? AND object_id=? ORDER BY id DESC LIMIT ?`, objectType, objectID, limit)
	if err != nil {
		return nil, fmt.Errorf("list audit: %w", err)
	}
	defer rows.Close()
	events := make([]repository.AuditEvent, 0)
	for rows.Next() {
		var e repository.AuditEvent
		var actor *int64
		var created string
		if err = rows.Scan(&e.ID, &actor, &e.RequestID, &e.Action, &e.ObjectType, &e.ObjectID, &e.Result, &e.DetailsJSON, &created); err != nil {
			return nil, fmt.Errorf("scan audit event: %w", err)
		}
		e.ActorID = actor
		e.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		events = append(events, e)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit events: %w", err)
	}
	return events, nil
}
