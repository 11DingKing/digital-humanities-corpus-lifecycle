package service

import (
	"context"
	"sync"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

type requestIDKey struct{}

type importReservation struct {
	material domain.Material
	replayed bool
	err      error
}

var materialImports sync.Map

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}
func RequestID(ctx context.Context) string {
	if id, ok := ctx.Value(requestIDKey{}).(string); ok && id != "" {
		return id
	}
	return "system"
}
