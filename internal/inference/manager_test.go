package inference

import (
	"context"
	"errors"
	"testing"
	"time"
)

type providerFunc func(context.Context, Request) (Response, error)

func (f providerFunc) Complete(c context.Context, r Request) (Response, error) { return f(c, r) }
func TestReservationAndCancellation(t *testing.T) {
	entered := make(chan struct{})
	done := make(chan error, 1)
	m, e := New(Config{Tokens: 10, Cost: 10, Concurrency: 2, Attempts: 1, Timeout: time.Second}, providerFunc(func(c context.Context, r Request) (Response, error) {
		close(entered)
		<-c.Done()
		return Response{}, c.Err()
	}))
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := Request{Model: "test", MaxTokens: 8}
	go func() { _, e := m.Complete(ctx, r, 8, 8); done <- e }()
	<-entered
	if _, e = m.Complete(ctx, r, 8, 8); !errors.Is(e, ErrBudget) {
		t.Fatal(e)
	}
	cancel()
	if e = <-done; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if s := m.Stats(); s.Active != 0 || s.RemainingTokens != 2 || s.RemainingCost != 2 {
		t.Fatal(s)
	}
}
func TestSettlementAndRetry(t *testing.T) {
	calls := 0
	m, _ := New(Config{Tokens: 10, Cost: 10, Concurrency: 1, Attempts: 2, Timeout: time.Second}, providerFunc(func(context.Context, Request) (Response, error) {
		calls++
		if calls == 1 {
			return Response{}, &Rejected{Retry: true}
		}
		return Response{Tokens: 3, Cost: 2, UsageKnown: true}, nil
	}))
	_, e := m.Complete(context.Background(), Request{Model: "test", MaxTokens: 5}, 8, 8)
	if e != nil || calls != 2 {
		t.Fatal(e, calls)
	}
	if s := m.Stats(); s.RemainingTokens != 7 || s.RemainingCost != 8 || s.Active != 0 {
		t.Fatal(s)
	}
}
