package runtime

import (
	"context"
	"errors"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

// Mock is immutable, performs no external effects, and reports no model usage.
type Mock struct {
	steps uint64
	delay time.Duration
}

func NewMock(steps uint64, delay time.Duration) (*Mock, error) {
	if steps == 0 || delay < 0 {
		return nil, errors.New("mock steps must be positive and delay nonnegative")
	}
	return &Mock{steps: steps, delay: delay}, nil
}

func (m *Mock) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	timer := time.NewTimer(m.delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return process.Result{}, ctx.Err()
	case <-timer.C:
	}
	if a.Step+1 >= m.steps {
		return process.Result{Next: process.Completed}, nil
	}
	return process.Result{Next: process.Ready}, nil
}
