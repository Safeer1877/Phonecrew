package main

import (
	"context"
	"sync"
	"time"
)

// remembered keeps the answer of a slow question for a moment. Whoever asks
// while the question is being answered waits for the same answer.
type remembered[T any] struct {
	ask func(context.Context) (T, error)
	max time.Duration // how old an answer may be

	mu     sync.Mutex
	answer T
	at     time.Time
}

func (r *remembered[T]) get(ctx context.Context) (T, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.at.IsZero() && time.Since(r.at) < r.max {
		return r.answer, nil
	}
	answer, err := r.ask(ctx)
	if err == nil {
		r.answer, r.at = answer, time.Now()
	}
	return answer, err
}

// forget makes the next get ask again. Call it after changing what the answer
// is about.
func (r *remembered[T]) forget() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.at = time.Time{}
}
