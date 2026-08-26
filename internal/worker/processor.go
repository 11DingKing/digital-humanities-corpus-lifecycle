package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
)

type LiteraryProcessor struct{}

func (LiteraryProcessor) Process(ctx context.Context, job domain.ComputeJob, checkpoint func(string) error) (string, error) {
	steps := []string{"tokenize", "normalize", "segment", "aggregate"}
	start := 0
	for i, step := range steps {
		if step == job.Checkpoint {
			start = i + 1
		}
	}
	for i := start; i < len(steps); i++ {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}
		if err := checkpoint(steps[i]); err != nil {
			return "", fmt.Errorf("save %s checkpoint: %w", steps[i], err)
		}
	}
	result := map[string]any{"algorithm": job.Algorithm, "completed_steps": steps, "parameter_digest": len(strings.TrimSpace(job.ParametersJSON))}
	raw, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("marshal analysis result: %w", err)
	}
	return string(raw), nil
}
