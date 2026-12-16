package inference

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAccountIsolationAndRetention(t *testing.T) {
	m, _ := New(Config{Tokens: 20, Cost: 20, Concurrency: 1, Attempts: 1, Timeout: time.Second}, providerFunc(func(context.Context, Request) (Response, error) { return Response{}, errors.New("uncertain") }))
	for _, id := range []string{"a", "b"} {
		if e := m.RegisterAccount(id, 5, 5); e != nil {
			t.Fatal(e)
		}
	}
	r := Request{AgentID: "a", Model: "fake", MaxTokens: 5}
	m.Complete(context.Background(), r, 5, 5)
	m.RegisterAccount("a", 100, 100)
	if _, e := m.Complete(context.Background(), r, 5, 5); !errors.Is(e, ErrBudget) {
		t.Fatal(e)
	}
	b, _ := m.Account("b")
	if b.RemainingTokens != 5 {
		t.Fatal(b)
	}
	if m.Stats().RemainingTokens != 15 {
		t.Fatal(m.Stats())
	}
}
func TestPanicTimeoutAndViolation(t *testing.T) {
	for _, kind := range []string{"panic", "timeout", "violation"} {
		t.Run(kind, func(t *testing.T) {
			m, _ := New(Config{Tokens: 10, Cost: 10, Concurrency: 1, Attempts: 2, Timeout: time.Millisecond}, providerFunc(func(c context.Context, _ Request) (Response, error) {
				switch kind {
				case "panic":
					panic("private")
				case "timeout":
					<-c.Done()
					return Response{}, c.Err()
				default:
					return Response{Tokens: 20, UsageKnown: true}, nil
				}
			}))
			_, e := m.Complete(context.Background(), Request{Model: "fake", MaxTokens: 5}, 5, 5)
			if e == nil || m.Stats().Active != 0 {
				t.Fatal(e, m.Stats())
			}
			if kind == "violation" {
				if _, e = m.Complete(context.Background(), Request{Model: "fake", MaxTokens: 1}, 1, 0); !errors.Is(e, ErrBudget) {
					t.Fatal(e)
				}
			} else if m.Stats().RemainingTokens != 5 {
				t.Fatal(m.Stats())
			}
		})
	}
}
func TestRateAdmission(t *testing.T) {
	m, _ := New(Config{Tokens: 20, Concurrency: 1, Attempts: 1, Timeout: time.Second, MinInterval: time.Hour}, providerFunc(func(context.Context, Request) (Response, error) { return Response{}, nil }))
	r := Request{Model: "fake", MaxTokens: 1}
	m.Complete(context.Background(), r, 1, 0)
	if _, e := m.Complete(context.Background(), r, 1, 0); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	if m.Stats().RemainingTokens != 19 {
		t.Fatal(m.Stats())
	}
}
